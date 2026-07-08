# Variable names mirror iac/aws/variables.tf.
variable "location" {
  description = "Azure region (translation of aws_region)"
  type        = string
  default     = "eastus"
}

variable "app_name" {
  description = "app:name cost tag"
  type        = string
  default     = "datavault"
}

variable "project_name" {
  description = "app:projectName cost tag"
  type        = string
  default     = "data-versioning"
}

variable "component" {
  description = "app:component cost tag"
  type        = string
  default     = "versioning-wipeout"
}

variable "team_name" {
  description = "app:teamName cost tag"
  type        = string
  default     = "mlops-platform"
}

variable "env" {
  description = "app:env cost tag (dev|staging|prod)"
  type        = string
  default     = "dev"

  validation {
    condition     = contains(["dev", "staging", "prod"], var.env)
    error_message = "env must be dev, staging or prod."
  }
}
