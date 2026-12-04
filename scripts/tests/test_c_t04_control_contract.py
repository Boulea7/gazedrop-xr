"""C-T04 contract guard: loopback control-token seam and launcher passthrough.

C-T04 hardened the loopback control plane (token auth, tightened CORS,
beam/file convergence). The Go implementation and its tests live in
daemon/internal/server; the remaining integration-side seam called out by the
contract is that the repository launcher (scripts/gazedrop-up.sh) keeps
forwarding caller flags and the inherited GAZEDROP_CONTROL_TOKEN environment to
gazedropd. Documentation updates to docs/PROTOCOL.md and skills/gazedrop/SKILL.md
belong to zone E and are intentionally not touched this round.
"""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(rel: str) -> str:
    return (ROOT / rel).read_text(encoding="utf-8")


class CT04ControlPlaneContractTest(unittest.TestCase):
    def test_daemon_flag_reads_control_token_from_env(self):
        main_go = read("daemon/cmd/gazedropd/main.go")
        self.assertIn(
            'flag.String("control-token", os.Getenv("GAZEDROP_CONTROL_TOKEN")',
            main_go,
        )
        self.assertIn("ControlToken:     *controlToken", main_go)

    def test_server_enforces_constant_time_token_on_control_routes(self):
        server_go = read("daemon/internal/server/server.go")
        self.assertIn('const controlTokenHeader = "X-GazeDrop-Control-Token"', server_go)
        self.assertIn("subtle.ConstantTimeCompare", server_go)
        self.assertIn('writeError(w, http.StatusUnauthorized, "valid local control token required")', server_go)
        # The readiness/health route must remain outside the control middleware
        # so launcher health probes work even when a token is configured.
        self.assertIn('mux.HandleFunc("GET /api/v1/health", s.handleHealth)', server_go)
        # CORS must allow the custom token header (C-T04 section 3).
        self.assertIn("X-GazeDrop-Control-Token", server_go)

    def test_launcher_forwards_extra_args_and_documents_token_env(self):
        launcher = read("scripts/gazedrop-up.sh")
        self.assertIn('nohup "${BIN}" "${CMD_ARGS[@]}" "$@"', launcher)
        self.assertIn("GAZEDROP_CONTROL_TOKEN", launcher)
        self.assertIn("--control-token", launcher)
        # The launcher only documents/passes through the token; it must never
        # define a default secret or write one to disk.
        self.assertNotRegex(launcher, r"^\s*(export\s+)?GAZEDROP_CONTROL_TOKEN\s*=", re.M)


if __name__ == "__main__":
    unittest.main()
