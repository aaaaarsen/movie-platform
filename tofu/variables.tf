variable "region" {
  description = "AWS region."
  type        = string
  default     = "eu-central-1"
}

variable "project" {
  description = "Name prefix for all resources."
  type        = string
  default     = "movie-platform"
}

variable "environment" {
  description = "Environment name (used in the Name tag)."
  type        = string
  default     = "prod"
}

variable "ami_id" {
  description = "Fedora Cloud Base AMI for the region."
  type        = string
  default     = "ami-0a6d5817110dc85fb"
}

variable "ssh_user" {
  description = "Login user of the AMI (Fedora Cloud images use 'fedora')."
  type        = string
  default     = "fedora"
}

variable "instance_type" {
  description = "t3.small (2 GiB) is the minimum that comfortably runs PostgreSQL + Prometheus + Grafana."
  type        = string
  default     = "t3.small"
}

variable "root_volume_gb" {
  type    = number
  default = 20
}

variable "ssh_public_key_path" {
  description = "Path to the public key that gets installed for ssh_user."
  type        = string
  default     = "~/.ssh/shortener_key.pub"
}

variable "ssh_private_key_path" {
  description = "Path to the matching private key (written into the generated Ansible inventory)."
  type        = string
  default     = "~/.ssh/shortener_key"
}

variable "admin_cidrs" {
  description = "CIDR blocks allowed to reach SSH (22). Use your own IP, e.g. [\"203.0.113.7/32\"]."
  type        = list(string)

  validation {
    condition     = length(var.admin_cidrs) > 0 && !contains(var.admin_cidrs, "0.0.0.0/0")
    error_message = "admin_cidrs must be non-empty and must not contain 0.0.0.0/0 (SSH must not be open to the world)."
  }
}

variable "vpc_cidr" {
  type    = string
  default = "10.20.0.0/16"
}

variable "public_subnet_cidr" {
  type    = string
  default = "10.20.1.0/24"
}

variable "backup_retention_days" {
  description = "S3 lifecycle: delete backup objects after this many days."
  type        = number
  default     = 30
}
