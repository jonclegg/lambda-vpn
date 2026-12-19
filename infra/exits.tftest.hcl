mock_provider "aws" {}

variables {
  # Mocked plans only need a stable file to hash.
  package_file = "main.tf"
  account_id   = "123456789012"
  locations    = { eu-north-1 = "Sweden", ap-northeast-1 = "Japan" }
}

run "regional_exits" {
  command = plan
  assert {
    condition = length(aws_lambda_function.exit) == 2 && alltrue([
      for region, endpoint in aws_lambda_function_url.exit :
      endpoint.authorization_type == "AWS_IAM" && endpoint.invoke_mode == "RESPONSE_STREAM" && endpoint.region == region
    ])
    error_message = "Every location needs an authenticated streaming URL in the selected region."
  }
  assert {
    condition = alltrue([for region, exit in aws_lambda_function.exit :
      exit.region == region && exit.timeout == 900 && exit.architectures == tolist(["arm64"]) &&
      aws_cloudwatch_log_group.exit[region].retention_in_days == 7
    ])
    error_message = "Check Lambda and log settings."
  }
}

run "reject_bad_account" {
  command = plan
  variables { account_id = "wrong" }
  expect_failures = [var.account_id]
}

run "reject_empty_menu" {
  command = plan
  variables { locations = {} }
  expect_failures = [var.locations]
}

run "attach_client_policy" {
  command = plan
  variables { client_role_name = "MyVpnClient" }
  assert {
    condition     = aws_iam_role_policy_attachment.client[0].role == "MyVpnClient"
    error_message = "Only attach the policy to the selected client role."
  }
}
