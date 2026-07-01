# Wipeout engine runtime role: the ONLY principal allowed to hard-delete
# tenant objects and their versions across tiers.
data "aws_iam_policy_document" "orchestrator_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "orchestrator" {
  name               = "${var.app_name}-${var.env}-wipeout"
  assume_role_policy = data.aws_iam_policy_document.orchestrator_assume.json
}

resource "aws_iam_role_policy" "orchestrator" {
  name = "wipeout-runtime"
  role = aws_iam_role.orchestrator.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid    = "PurgeTenantPrefixes"
        Effect = "Allow"
        Action = [
          "s3:DeleteObject",
          "s3:DeleteObjectVersion",
          "s3:GetObject",
        ]
        Resource = [for b in aws_s3_bucket.tier : "${b.arn}/tenants/*"]
      },
      {
        Sid      = "ListTiers"
        Effect   = "Allow"
        Action   = ["s3:ListBucket", "s3:ListBucketVersions"]
        Resource = [for b in aws_s3_bucket.tier : b.arn]
      },
    ]
  })
}

# Versioning sync role: writes manifests, may never delete data.
resource "aws_iam_role" "versioning_sync" {
  name               = "${var.app_name}-${var.env}-versioning-sync"
  assume_role_policy = data.aws_iam_policy_document.orchestrator_assume.json
}

resource "aws_iam_role_policy" "versioning_sync" {
  name = "sync-runtime"
  role = aws_iam_role.versioning_sync.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["s3:PutObject", "s3:GetObject", "s3:ListBucket"]
      Resource = [aws_s3_bucket.metadata.arn, "${aws_s3_bucket.metadata.arn}/*"]
    }]
  })
}
