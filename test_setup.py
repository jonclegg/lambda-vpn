"""Offline checks of the first-install command. Never deploy or run sudo."""
import io
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import call, patch

import setup


class SetupTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.addCleanup(os.chdir, os.getcwd())
        os.chdir(directory.name)
        Path("infra").mkdir()
        self.settings = Path("infra/terraform.tfvars")
        self.config = Path(directory.name) / "Library/Application Support/Lambda VPN/config.json"
        self.install = call(["bash", "macos/install.sh", str(self.config)], check=True)
        self.replace(patch.dict(os.environ))
        self.replace(patch("sys.stdout", new_callable=io.StringIO))
        self.replace(patch("setup.shutil.which", return_value="/bin/tool"))
        self.replace(patch("setup.Path.home", return_value=Path(directory.name)))
        self.exists = self.replace(patch("setup.Path.exists", return_value=False))
        self.answers = self.replace(patch("builtins.input"))
        self.output = self.replace(patch("setup.subprocess.check_output"))
        self.run = self.replace(patch("setup.subprocess.run"))

    def replace(self, replacement):
        self.addCleanup(replacement.stop)
        return replacement.start()

    def test_both(self):
        self.answers.side_effect = ["both", "7 8", "client", "vpn-test", "deploy"]
        self.output.side_effect = ["123456789012", "123456789012", "user@example.com", "user@example.com", "True"]
        setup.setup()
        self.assertEqual(os.environ["AWS_PROFILE"], "client")
        self.assertEqual(self.settings.read_text(), 'account_id = "123456789012"\nlocations = {\n'
                         '  eu-north-1 = "Sweden"\n  eu-west-2 = "United Kingdom"\n}\n')
        google = ["bash", "infra/google/deploy.sh"]
        project = ["vpn-test", "user@example.com"]
        regions = ["europe-north2", "europe-west2"]
        self.assertEqual(self.run.call_args_list, [
            call(["bash", "deploy.sh", "deploy"], check=True),
            call([sys.executable, "configure.py", "--terraform"], check=True),
            call(google + ["setup"] + project, check=True),
            call(google + ["deploy"] + project + regions, check=True),
            call(google + ["configure"] + project + regions, check=True),
            self.install,
        ])

    def test_google_only_defaults_to_sweden(self):
        self.answers.side_effect = ["google", "", "vpn-test", "deploy"]
        self.output.side_effect = ["user@example.com", "user@example.com", "True"]
        setup.setup()
        self.assertFalse(self.settings.is_file())
        self.assertEqual(len(self.run.call_args_list), 4)
        self.assertEqual(self.run.call_args_list[1].args[0][5:], ["europe-north2"])
        self.assertEqual(self.run.call_args, self.install)

    def test_stop_before_mutation(self):
        for answers, replies in [
            (["aws", "1 1"], []),
            (["aws", "0"], []),
            (["aws", "", "client", "cancel"], ["123456789012", "123456789012"]),
            (["aws", "", "client"], ["unknown", "unknown"]),
            (["aws", "", "client"], ["123456789012", "111111111111"]),
            (["google", "", "vpn-test"], ["user@example.com", "other@example.com"]),
            (["google", "all", "vpn-test"], ["user@example.com", "user@example.com", "False"]),
        ]:
            with self.subTest(answers=answers):
                self.answers.side_effect = answers
                self.output.side_effect = replies
                with self.assertRaises(SystemExit):
                    setup.setup()
                self.assertFalse(self.settings.is_file())
                self.run.assert_not_called()

    def test_existing_installation(self):
        self.exists.return_value = True
        with self.assertRaisesRegex(SystemExit, "Existing VPN"):
            setup.setup()
        self.answers.assert_not_called()
        self.run.assert_not_called()

    def test_existing_state(self):
        self.answers.side_effect = ["aws"]
        Path("infra/terraform.tfstate").touch()
        with self.assertRaisesRegex(SystemExit, "state already exist"):
            setup.setup()
        self.run.assert_not_called()

    def test_no_install_after_deployment_failure(self):
        self.answers.side_effect = ["aws", "all", "client", "deploy"]
        self.output.return_value = "123456789012"
        self.run.side_effect = subprocess.CalledProcessError(1, ["bash"])
        with self.assertRaises(subprocess.CalledProcessError):
            setup.setup()
        self.run.assert_called_once_with(["bash", "deploy.sh", "deploy"], check=True)
        self.assertEqual(self.settings.read_text().count(' = "'), 10)
