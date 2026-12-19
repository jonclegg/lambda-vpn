#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
export AWS_PROFILE=jclegg AWS_REGION="${AWS_REGION:-eu-north-1}"
directory=$(mktemp -d)
name=stealthbox-mac-vpn
case "${1:-}" in
 test) name="$name-$(openssl rand -hex 5)" ;;
 deploy) ;;
 *) echo 'Usage: bash deploy.sh test|deploy' >&2; exit 2 ;;
esac
cleanup(){
 rm -rf "$directory"
 if [[ "$1" == test && "${created:-}" == yes ]]; then
  aws lambda delete-function --function-name "$name"
  sleep 12
  group="/aws/lambda/$name"
  if [[ $(aws logs describe-log-groups --log-group-name-prefix "$group" --query 'length(logGroups)') != 0 ]]; then
   aws logs delete-log-group --log-group-name "$group"
  fi
 fi
}
trap 'cleanup "$1"' EXIT
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -ldflags="-s -w" -o "$directory/bootstrap" ./cmd/exit
(cd "$directory" && zip -q exit.zip bootstrap)
role=$(aws iam get-role --role-name stealthbox-tunnel-exit --query Role.Arn --output text)
aws lambda create-function --function-name "$name" --role "$role" --runtime provided.al2023 \
 --handler bootstrap --architectures arm64 --timeout 900 --memory-size 256 \
 --logging-config LogFormat=JSON,ApplicationLogLevel=ERROR,SystemLogLevel=WARN \
 --zip-file "fileb://$directory/exit.zip" --query FunctionName >&2
created=yes
aws lambda wait function-active-v2 --function-name "$name"
aws lambda put-function-concurrency --function-name "$name" --reserved-concurrent-executions 3 >&2
url=$(aws lambda create-function-url-config --function-name "$name" --auth-type AWS_IAM \
 --invoke-mode RESPONSE_STREAM --query FunctionUrl --output text)
if [[ "$1" == test ]]; then
 go run ./cmd/check "$url"
else
 printf '%s\n' "$url"
fi
