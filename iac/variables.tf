variable "aws_region" {
  description = "Deployment region"
  type        = string
  default     = "us-east-1"
}

variable "app_name" {
  description = "app:name default tag"
  type        = string
  default     = "datavault"
}

variable "project_name" {
  description = "app:projectName default tag"
  type        = string
  default     = "data-versioning"
}

variable "component" {
  description = "app:component default tag"
  type        = string
  default     = "versioning-wipeout"
}

variable "team_name" {
  description = "app:teamName default tag"
  type        = string
  default     = "mlops-platform"
}

variable "env" {
  description = "app:env default tag (dev|staging|prod)"
  type        = string
  default     = "dev"

  validation {
    condition     = contains(["dev", "staging", "prod"], var.env)
    error_message = "env must be dev, staging or prod."
  }
}
