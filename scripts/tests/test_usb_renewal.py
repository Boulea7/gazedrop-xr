import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "renew-usb-peer.sh"
PICO = {"peer_id": "test-peer", "display_name": "Test headset", "device_kind": "pico-space-pro"}
# Each mock consumes one expected operation. Real jq parses the HTTP response.
MOCK = '''#!/usr/bin/env python3
import json, os, sys
from pathlib import Path
plan = Path(os.environ["TEST_PLAN"])
steps = json.loads(plan.read_text())
expected, output, status = steps.pop(0)
if Path(sys.argv[0]).name == "sleep":
    action = "wait " + sys.argv[1]
elif sys.argv[-1] == "http://127.0.0.1:24998/api/v1/self":
    action = "read"
else:
    assert sys.argv[-1] == "http://127.0.0.1:9499/api/v1/peers/announce"
    card = json.loads(sys.argv[sys.argv.index("--data-binary") + 1])
    assert card["addresses"] == ["127.0.0.1"] and card["port"] == 24998
    action = "register " + card["peer_id"]
assert action == expected, (action, expected)
plan.write_text(json.dumps(steps))
print(output)
sys.exit(status)
'''


class USBRenewalTest(unittest.TestCase):
    def run_plan(self, steps, expected_exit):
        with tempfile.TemporaryDirectory() as temp:
            directory = Path(temp)
            for name in ["curl", "sleep"]:
                executable = directory / name
                executable.write_text(MOCK)
                executable.chmod(0o700)
            plan = directory / "plan.json"
            plan.write_text(json.dumps(steps))
            env = dict(os.environ, TEST_PLAN=str(plan), PATH=temp + os.pathsep + os.environ["PATH"])
            result = subprocess.run(["bash", SCRIPT], env=env, capture_output=True, text=True, timeout=10)
            self.assertEqual(result.returncode, expected_exit, result.stderr)
            self.assertEqual(json.loads(plan.read_text()), [], result.stderr)

    def test_transient_read_json_and_register_failures_recover_for_the_same_device(self):
        read = ("read", json.dumps(PICO), 0)
        register = ("register test-peer", "", 0)
        retry = ("wait 5", "", 0)
        self.run_plan([
            read, register, ("wait 30", "", 0), ("read", "", 22), retry,
            ("read", "{", 0), retry, read, ("register test-peer", "", 22), retry,
            read, register, ("wait 30", "", 77),
        ], 77)

    def test_new_identity_after_a_failed_first_registration_is_never_announced(self):
        for changed in [dict(PICO, peer_id="other"), dict(PICO, device_kind="mac")]:
            with self.subTest(changed=changed):
                self.run_plan([
                    ("read", json.dumps(PICO), 0), ("register test-peer", "", 22), ("wait 5", "", 0),
                    ("read", json.dumps(changed), 0),
                ], 2)

    def test_four_consecutive_empty_or_unreachable_reads_stop(self):
        self.run_plan([("read", "", 0), ("wait 5", "", 0)] * 3 + [("read", "", 22)], 1)
