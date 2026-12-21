output "public_ip" {
  description = "Elastic IP of the VM."
  value       = aws_eip.vm.public_ip
}

output "instance_id" {
  value = aws_instance.vm.id
}

output "security_group_id" {
  value = aws_security_group.vm.id
}

output "backup_bucket" {
  value = aws_s3_bucket.backups.id
}

output "app_url" {
  value = "https://${aws_eip.vm.public_ip}/"
}

output "grafana_url" {
  value = "https://${aws_eip.vm.public_ip}/grafana/"
}

output "ssh_command" {
  value = "ssh -i ${var.ssh_private_key_path} ${var.ssh_user}@${aws_eip.vm.public_ip}"
}
