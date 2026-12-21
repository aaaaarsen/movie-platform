SHELL := /bin/bash
ANSIBLE := cd ansible && ansible-playbook --vault-password-file .vault_pass
TAG ?= 1.0.0

.DEFAULT_GOAL := help
.PHONY: help test lint image infra deploy smoke restore-test up recreate destroy-app destroy-infra

help: ## Show this help
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

test: ## Run Go vet + unit tests
	cd app && go vet ./... && go test ./...

lint: ## yamllint, ansible-lint, tofu fmt
	yamllint -c .yamllint ansible .github
	cd ansible && ansible-lint
	cd tofu && tofu fmt -check -recursive

image: ## Build the container image locally with Podman
	podman build -t docker.io/aaaaarsen/movie-api:$(TAG) app

infra: ## Create/update the AWS infrastructure (writes ansible/inventory/hosts.ini)
	cd tofu && tofu init && tofu apply

deploy: ## Configure the VM and deploy the stack
	$(ANSIBLE) site.yml -e app_tag=$(TAG)

smoke: ## End-to-end smoke test
	$(ANSIBLE) smoke_test.yml

restore-test: ## Backup + restore drill
	$(ANSIBLE) restore_test.yml

up: infra ## Everything from scratch: infra -> deploy -> smoke
	cd ansible && until ansible movie -m ping >/dev/null 2>&1; do echo "waiting for SSH..."; sleep 10; done
	$(MAKE) deploy smoke

recreate: ## Replace the VM and rebuild it from scratch
	cd tofu && tofu apply -replace=aws_instance.vm
	cd ansible && until ansible movie -m ping >/dev/null 2>&1; do echo "waiting for SSH..."; sleep 10; done
	$(MAKE) deploy smoke

destroy-app: ## Remove the stack from the VM (keeps data)
	$(ANSIBLE) destroy.yml -e confirm_destroy=yes

destroy-infra: ## Destroy all AWS resources
	cd tofu && tofu destroy
