import json
import os
import stat
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import configure


class ConfigurationTests(unittest.TestCase):
    def test_terraform_configuration(self):
        exits = {"eu-north-1": {"Country": "Sweden", "URL": "https://example.lambda-url.eu-north-1.on.aws/"}}
        with tempfile.TemporaryDirectory() as home, patch.dict(os.environ, HOME=home, AWS_PROFILE="vpn-client"), \
                patch("shutil.which", return_value="/usr/local/bin/aws"), \
                patch("subprocess.check_output", return_value=json.dumps(exits)) as output:
            path = Path(home) / "Library/Application Support/Lambda VPN/config.json"
            path.parent.mkdir(parents=True)
            path.write_text('{"IdleMinutes": 37}')
            configure.main(["--terraform"])
            self.assertEqual(output.call_args.args[0][-3:], ["output", "-json", "exits"])
            self.assertEqual(json.loads(path.read_text()), {
                "AWSProfile": "vpn-client", "AWSCLI": "/usr/local/bin/aws",
                "UID": os.getuid(), "IdleMinutes": 37, "Exits": exits,
            })
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
            previous = path.read_bytes()
            with patch.dict(os.environ, AWS_PROFILE="bad profile"), self.assertRaises(ValueError):
                configure.main(["--terraform"])
            self.assertEqual(path.read_bytes(), previous)
            output.return_value = json.dumps({"us-east-1": exits["eu-north-1"]})
            with self.assertRaises(ValueError):
                configure.main(["--terraform"])
            self.assertEqual(path.read_bytes(), previous)

    def test_profile_required(self):
        with patch.dict(os.environ, AWS_PROFILE=""):
            with self.assertRaises(SystemExit):
                configure.make_config({})


if __name__ == "__main__":
    unittest.main()
