import re
from pathlib import Path
import stat
import unittest


ROOT = Path(__file__).resolve().parents[2]
PACKAGING = ROOT / "packaging" / "macos"


class PackagingContractTest(unittest.TestCase):
    def test_required_packaging_files_exist_and_executable(self):
        required_scripts = [
            "build-package.sh",
            "install.sh",
            "uninstall.sh",
            "verify-package.sh",
            "app-launcher.sh",
        ]
        for name in required_scripts:
            path = PACKAGING / name
            self.assertTrue(path.is_file(), f"missing {path}")
            self.assertTrue(
                path.stat().st_mode & stat.S_IXUSR,
                f"{name} must be executable",
            )
        for name in ("README.md", "Info.plist.template", ".gitignore"):
            self.assertTrue((PACKAGING / name).is_file(), f"missing {name}")

    def test_build_script_produces_versioned_tarball_app_and_checksums(self):
        build = (PACKAGING / "build-package.sh").read_text(encoding="utf-8")
        self.assertIn("npm run build", build)
        self.assertIn("GOOS=darwin GOARCH=\"$arch\"", build)
        self.assertIn("build_arch arm64", build)
        self.assertIn("build_arch amd64", build)
        self.assertIn("lipo", build)
        self.assertIn("SHA256SUMS", build)
        self.assertIn("GazeDrop Companion.app", build)
        self.assertIn("iconutil", build)
        # Version must come from the single Go source of truth.
        self.assertIn("daemon/internal/server/server.go", build)
        self.assertRegex(build, r'const Version = "')

    def test_installer_supports_isolated_prefix_and_plist_render(self):
        install = (PACKAGING / "install.sh").read_text(encoding="utf-8")
        self.assertIn('PREFIX="${PREFIX:-$HOME/.gazedrop}"', install)
        self.assertIn("--print-launchd-plist", install)
        self.assertIn("--launchd", install)
        self.assertIn("dev.gazedrop.companion", install)
        # The LaunchAgent must stay loopback-only with the bundled web dir.
        self.assertIn("127.0.0.1:${PORT}", install)
        self.assertIn("--web-dir", install)
        self.assertIn("--no-mdns", install)

    def test_uninstaller_supports_purge(self):
        uninstall = (PACKAGING / "uninstall.sh").read_text(encoding="utf-8")
        self.assertIn("--purge", uninstall)
        self.assertIn("launchctl unload", uninstall)

    def test_verify_harness_covers_transfer_and_app_lifecycle(self):
        verify = (PACKAGING / "verify-package.sh").read_text(encoding="utf-8")
        for marker in (
            "shasum -c SHA256SUMS",
            "bash \"$PKG/install.sh\"",
            "wait_health",
            'send "$TESTFILE"',
            "inbox --pending --json",
            'approve "$ITEM_ID"',
            "SRC_SHA",
            "GazeDrop Companion.app",
            "bash \"$PKG/uninstall.sh\"",
            "PACKAGING VERIFY OK",
        ):
            self.assertIn(marker, verify, f"verify-package.sh missing {marker}")

    def test_repo_up_script_detects_packaged_layout_and_serves_web(self):
        up = (ROOT / "scripts" / "gazedrop-up.sh").read_text(encoding="utf-8")
        self.assertIn('${SCRIPT_DIR}/bin/gazedropd', up)
        self.assertIn('WEB_DIR="${ROOT_DIR}/web"', up)
        self.assertIn("--web-dir", up)
        # Existing repo-dev binary path must remain supported.
        self.assertIn("daemon/bin/gazedropd", up)

    def test_packaging_docs_and_scripts_contain_no_absolute_home_paths(self):
        # The zero-leak audit also covers this; guard the new packaging files.
        bad = re.compile(r"/Users/[A-Za-z0-9._-]+/Developer")
        for path in list(PACKAGING.rglob("*")) + [ROOT / "scripts" / "gazedrop-up.sh"]:
            if not path.is_file() or "dist" in path.parts:
                continue
            if path.suffix in {".sh", ".md", ".template", ".plist"} or path.name == ".gitignore":
                text = path.read_text(encoding="utf-8", errors="ignore")
                self.assertIsNone(bad.search(text), f"{path} contains an absolute home path")


if __name__ == "__main__":
    unittest.main()
