import unittest

from ios.export import export
from ios.locations import locations


CONFIG = {"AWSProfile": "mac-only", "Exits": {
    "eu-north-1": {"Country": "Sweden", "URL": "https://abc.lambda-url.eu-north-1.on.aws/"},
    "europe-north1": {"Country": "Finland", "Provider": "Google Cloud",
                      "URL": "https://vpn-123.europe-north1.run.app", "GoogleKey": "a" * 64}}}
AWS = {"AccessKeyId": "AKIAexample", "SecretAccessKey": "secret", "UserName": "device"}
GOOGLE = {"client_email": "device@test.iam.gserviceaccount.com", "private_key": "key"}


class ExportTests(unittest.TestCase):
    def test_provider_credentials_are_separate(self):
        exits = export(CONFIG, AWS, GOOGLE)["exits"]
        self.assertEqual(exits["eu-north-1"], {
            **locations(CONFIG)["eu-north-1"], "accessKeyId": "AKIAexample", "secretAccessKey": "secret"})
        self.assertEqual(exits["europe-north1"], {
            **locations(CONFIG)["europe-north1"], "serviceAccount": GOOGLE["client_email"],
            "privateKey": "key", "googleKey": "a" * 64})

    def test_rejects_temporary_credentials(self):
        with self.assertRaises(ValueError):
            export(CONFIG, {**AWS, "AccessKeyId": "ASIAexample", "SessionToken": "temporary"}, None)

    def test_aws_only(self):
        self.assertEqual(list(export(CONFIG, AWS, None)["exits"]), ["eu-north-1"])

    def test_google_only(self):
        self.assertEqual(list(export(CONFIG, None, GOOGLE)["exits"]), ["europe-north1"])

    def test_no_keys(self):
        with self.assertRaises(ValueError):
            export(CONFIG, None, None)

    def test_bundle_contains_only_public_fields(self):
        for location in locations(CONFIG).values():
            self.assertEqual(set(location), {"country", "provider", "url"})
