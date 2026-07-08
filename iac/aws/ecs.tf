# Wipeout orchestrator runtime. The task definition wires the SSM-backed
# API token; the ECS service itself is created when VPC networking is
# attached (subnets/SGs are environment-owned and out of this stack's scope).
resource "aws_ecs_cluster" "this" {
  name = "${var.app_name}-${var.env}"

  setting {
    name  = "containerInsights"
    value = "enabled"
  }
}

resource "aws_ecr_repository" "orchestrator" {
  name                 = "${var.app_name}-orchestrator"
  image_tag_mutability = "IMMUTABLE"

  image_scanning_configuration {
    scan_on_push = true
  }
}

resource "aws_cloudwatch_log_group" "orchestrator" {
  name              = "/ecs/${var.app_name}-${var.env}/orchestrator"
  retention_in_days = 30
}

resource "aws_iam_role" "task_execution" {
  name               = "${var.app_name}-${var.env}-task-exec"
  assume_role_policy = data.aws_iam_policy_document.orchestrator_assume.json
}

resource "aws_iam_role_policy_attachment" "task_execution" {
  role       = aws_iam_role.task_execution.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

resource "aws_iam_role_policy" "task_execution_ssm" {
  name = "read-project-secrets"
  role = aws_iam_role.task_execution.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["ssm:GetParameters"]
      Resource = "arn:aws:ssm:${var.aws_region}:${data.aws_caller_identity.current.account_id}:parameter${local.ssm_prefix}/*"
    }]
  })
}

resource "aws_ecs_task_definition" "orchestrator" {
  family                   = "${var.app_name}-orchestrator"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = aws_iam_role.task_execution.arn
  task_role_arn            = aws_iam_role.orchestrator.arn

  container_definitions = jsonencode([{
    name      = "orchestrator"
    image     = "${aws_ecr_repository.orchestrator.repository_url}:latest"
    essential = true
    portMappings = [{
      containerPort = 8090
      protocol      = "tcp"
    }]
    environment = [
      { name = "CHECKPOINT_DIR", value = "/var/lib/wipeout/checkpoints" },
      { name = "TIER_ROOT", value = "/var/lib/wipeout/tiers" },
      { name = "APP_ENV", value = var.env },
    ]
    secrets = [
      { name = "API_TOKEN", valueFrom = aws_ssm_parameter.secret["API_TOKEN"].arn },
    ]
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.orchestrator.name
        awslogs-region        = var.aws_region
        awslogs-stream-prefix = "orchestrator"
      }
    }
  }])
}
