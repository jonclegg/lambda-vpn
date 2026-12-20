import base64
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from ios.export import export, save


ROLE = "arn:aws:iam::123456789012:role/mobile"
CONFIG = {"AWSProfile": "vpn", "Exits": {
    "eu-north-1": {"Country": "Sweden", "URL": "https://abc.lambda-url.eu-north-1.on.aws/"},
    "europe-north1": {"Country": "Finland", "Provider": "Google Cloud",
                      "URL": "https://vpn-123.europe-north1.run.app", "GoogleKey": "a" * 64}}}


class ExportTests(unittest.TestCase):
    @patch("ios.export.subprocess.check_output")
    def test_both(self, command):
        token = "header." + base64.urlsafe_b64encode(b'{"exp":4102444800}').decode().rstrip("=") + ".sig"
        command.side_effect = [json.dumps({"Credentials": {
            "AccessKeyId": "id", "SecretAccessKey": "secret", "SessionToken": "session",
            "Expiration": "2100-01-01T00:00:00+00:00"}}), token]
        exits = export(CONFIG, ROLE, True)["exits"]
        arguments = command.call_args_list[0].args[0]
        policy = json.loads(arguments[arguments.index("--policy") + 1])
        for statement in policy["Statement"]:
            self.assertEqual(statement["Resource"], [
                "arn:aws:lambda:eu-north-1:123456789012:function:lambda-vpn-exit"])
        self.assertEqual(exits["eu-north-1"]["sessionToken"], "session")
        self.assertNotIn("googleKey", exits["eu-north-1"])
        self.assertEqual(exits["europe-north1"]["identityToken"], token)
        self.assertEqual(exits["europe-north1"]["expires"], "2100-01-01T00:00:00Z")
        self.assertNotIn("secretAccessKey", exits["europe-north1"])

    @patch("ios.export.subprocess.check_output", return_value="a.eyJleHAiOjF9.c")
    def test_expired(self, command):
        with self.assertRaisesRegex(ValueError, "Expired"):
            export(CONFIG, None, True)
        command.assert_called_once()

    def test_no_wildcards(self):
        with self.assertRaisesRegex(ValueError, "Invalid AWS region"):
            export({"Exits": {"*": {}}}, ROLE, False)

    @patch("ios.export.subprocess.check_output")
    def test_oversized_policy(self, command):
        regions = {f"eu-north-{number}": {} for number in range(25)}
        with self.assertRaisesRegex(ValueError, "Too many AWS regions"):
            export({"Exits": regions, "AWSProfile": "vpn"}, ROLE, False)
        command.assert_not_called()

    def test_private_file(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "profile.json"
            save(output, {"exits": {}})
            self.assertEqual(output.stat().st_mode & 0o777, 0o600)
            with self.assertRaises(FileExistsError):
                save(output, {})
