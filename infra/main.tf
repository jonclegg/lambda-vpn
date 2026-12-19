terraform {
  required_version = ">= 1.9"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

variable "account_id" {
  description = "Expected AWS account, checked before making any changes."
  type        = string
  validation {
    condition     = can(regex("^[0-9]{12}$", var.account_id))
    error_message = "Use your 12-digit AWS account ID."
  }
}

variable "package_file" {
  description = "Linux Arm64 Lambda archive built by deploy.sh."
  type        = string
}

variable "locations" {
  description = "AWS regions to provision and their names in the Mac menu."
  type        = map(string)
  default     = { eu-north-1 = "Sweden" }
  validation {
    condition     = length(var.locations) > 0 && alltrue([for region, country in var.locations : can(regex("^[a-z]{2}-[a-z]+-[0-9]+$", region)) && trimspace(country) != ""])
    error_message = "Specify at least one region and a nonempty country name."
  }
}

provider "aws" {
  region              = sort(keys(var.locations))[0]
  allowed_account_ids = [var.account_id]
}

resource "aws_iam_role" "exit" {
  name_prefix = "lambda-vpn-exit-"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Action    = "sts:AssumeRole"
      Effect    = "Allow"
      Principal = { Service = "lambda.amazonaws.com" }
    }]
  })
}

resource "aws_cloudwatch_log_group" "exit" {
  for_each          = var.locations
  region            = each.key
  name              = "/aws/lambda/lambda-vpn-exit"
  retention_in_days = 7
}

resource "aws_iam_role_policy" "logs" {
  name = "write-exit-logs"
  role = aws_iam_role.exit.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
      Resource = [for group in aws_cloudwatch_log_group.exit : "${group.arn}:*"]
    }]
  })
}

resource "aws_lambda_function" "exit" {
  for_each         = var.locations
  region           = each.key
  function_name    = "lambda-vpn-exit"
  role             = aws_iam_role.exit.arn
  depends_on       = [aws_iam_role_policy.logs]
  runtime          = "provided.al2023"
  handler          = "bootstrap"
  architectures    = ["arm64"]
  memory_size      = 256
  timeout          = 900
  filename         = var.package_file
  source_code_hash = filebase64sha256(var.package_file)
  logging_config {
    log_format            = "JSON"
    application_log_level = "ERROR"
    system_log_level      = "WARN"
  }
}

resource "aws_lambda_function_url" "exit" {
  for_each           = var.locations
  region             = each.key
  function_name      = aws_lambda_function.exit[each.key].function_name
  authorization_type = "AWS_IAM"
  invoke_mode        = "RESPONSE_STREAM"
}

resource "aws_iam_policy" "client" {
  name_prefix = "lambda-vpn-connect-"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect    = "Allow"
        Action    = "lambda:InvokeFunctionUrl"
        Resource  = [for exit in aws_lambda_function.exit : exit.arn]
        Condition = { StringEquals = { "lambda:FunctionUrlAuthType" = "AWS_IAM" } }
      },
      {
        Effect    = "Allow"
        Action    = "lambda:InvokeFunction"
        Resource  = [for exit in aws_lambda_function.exit : exit.arn]
        Condition = { Bool = { "lambda:InvokedViaFunctionUrl" = "true" } }
      }
    ]
  })
}

output "client_policy_arn" {
  value = aws_iam_policy.client.arn
}

output "exits" {
  value = { for region, endpoint in aws_lambda_function_url.exit :
    region => { Country = var.locations[region], URL = endpoint.function_url }
  }
}

variable "client_role_name" {
  description = "Optional existing same-account IAM role used by the Mac CLI profile."
  type        = string
  default     = null
}

resource "aws_iam_role_policy_attachment" "client" {
  count      = var.client_role_name == null ? 0 : 1
  role       = var.client_role_name
  policy_arn = aws_iam_policy.client.arn
}
