"""Exercise foreground process ownership without starting real AO or Go."""

import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import threading
import time
import unittest


LAUNCHER = Path(__file__).with_name("run-daemon.sh")
FAKE_TOOLS = r'''
import json
import os
from pathlib import Path
import shutil
import signal
import sys
import time

state = Path(os.environ["AO_TEST_STATE"])
tool = Path(sys.argv[0]).name
if tool == "go":
    if os.environ.get("AO_TEST_BUILD_FAIL"):
        sys.exit(19)
    if os.environ.get("AO_TEST_BUILD_WAIT"):
        def stop_build(signum, frame):
            (state / "build.stopped").touch()
            sys.exit(0)

        signal.signal(signal.SIGTERM, stop_build)
        (state / "build.json").write_text(json.dumps({"pid": os.getpid()}))
        while True:
            time.sleep(0.05)
    if os.environ.get("AO_TEST_BUILD_PAUSE"):
        (state / "build.started").touch()
        while (state / "build.pause").exists():
            time.sleep(0.05)
    binary = Path(sys.argv[sys.argv.index("-o") + 1])
    shutil.copy2(sys.argv[0], binary)
    sys.exit(0)

if tool == "ao" and sys.argv[1:] == ["status", "--json"]:
    if (state / "existing.json").exists():
        print((state / "existing.json").read_text())
    elif os.environ.get("AO_TEST_EXISTING"):
        print(json.dumps({"state": "ready", "pid": 123, "port": 3001}))
    elif (state / "ao.json").exists():
        print((state / "ao.json").read_text())
    else:
        print(json.dumps({"state": "stopped"}))
    sys.exit(0)

if tool == "ao" and os.environ.get("AO_TEST_DIRECT"):
    (state / "direct.json").write_text(json.dumps({
        "args": sys.argv[1:],
        "hasWebToken": bool(os.getenv("AO_WEB_LOGIN_TOKEN")),
        "hasWebSecret": bool(os.getenv("AO_WEB_SESSION_SECRET")),
        "hasCloudKey": bool(os.getenv("AO_API_KEY")),
        "updates": os.getenv("AO_HARNESS_UPDATE_CHECKS"),
        "piApprove": os.getenv("AO_WEB_PI_AUTO_APPROVE"),
        "defaultAgent": os.getenv("AO_AGENT"),
    }))
    sys.exit(0)

if tool == "ao":
    assert sys.argv[1:3] == ["serve", "--foreground"]
    if os.environ.get("AO_TEST_AO_FAIL"):
        sys.exit(17)
    record = {"state": "ready", "pid": os.getpid(), "port": int(sys.argv[4]),
              "noPassword": os.getenv("AO_WEB_NO_PASSWORD"),
              "hasWebToken": bool(os.getenv("AO_WEB_LOGIN_TOKEN")),
              "hasWebSecret": bool(os.getenv("AO_WEB_SESSION_SECRET")),
              "hasCloudKey": bool(os.getenv("AO_API_KEY")),
              "updates": os.getenv("AO_HARNESS_UPDATE_CHECKS"),
              "piApprove": os.getenv("AO_WEB_PI_AUTO_APPROVE"),
              "defaultAgent": os.getenv("AO_AGENT"),
              "telemetry": os.getenv("AO_TELEMETRY_REMOTE")}
else:
    record = {"pid": os.getpid(), "listen": os.environ["AO_WEB_LISTEN"],
              "ao": os.environ["AO_WEB_AO_URL"],
              "noPassword": os.getenv("AO_WEB_NO_PASSWORD"),
              "hasWebToken": bool(os.getenv("AO_WEB_LOGIN_TOKEN")),
              "defaultAgent": os.getenv("AO_WEB_DEFAULT_AGENT"),
              "codexApprovalMode": os.getenv("AO_WEB_CODEX_APPROVAL_MODE"),
              "orchestratorAgent": os.getenv("AO_WEB_ORCHESTRATOR_AGENT"),
              "orchestratorModel": os.getenv("AO_WEB_ORCHESTRATOR_MODEL"),
              "orchestratorEffort": os.getenv("AO_WEB_ORCHESTRATOR_EFFORT"),
              "orchestratorRules": os.getenv("AO_WEB_ORCHESTRATOR_RULES"),
              "workerAgent": os.getenv("AO_WEB_WORKER_AGENT"),
              "workerModel": os.getenv("AO_WEB_WORKER_MODEL"),
              "workerEffort": os.getenv("AO_WEB_WORKER_EFFORT"),
              "reviewerAgent": os.getenv("AO_WEB_REVIEWER_AGENT"),
              "reviewerModel": os.getenv("AO_WEB_REVIEWER_MODEL"),
              "reviewerEffort": os.getenv("AO_WEB_REVIEWER_EFFORT")}

def stop(signum, frame):
    (state / (tool + ".stopped")).touch()
    sys.exit(0)

signal.signal(signal.SIGTERM, stop)
signal.signal(signal.SIGINT, stop)
pending = state / (tool + ".tmp")
pending.write_text(json.dumps(record))
pending.replace(state / (tool + ".json"))
if tool == "ao-web" and os.environ.get("AO_TEST_WEB_FAIL"):
    sys.exit(23)
while True:
    time.sleep(0.05)
'''


class ForegroundTest(unittest.TestCase):
    def setUp(self):
        self.sandbox = tempfile.TemporaryDirectory()
        self.addCleanup(self.sandbox.cleanup)
        self.state = Path(self.sandbox.name)
        for name in ("ao", "go"):
            command = self.state / name
            command.write_text(f"#!{sys.executable}\n" + FAKE_TOOLS)
            command.chmod(0o755)
        self.env = {
            **os.environ,
            "PATH": str(self.state) + os.pathsep + os.environ["PATH"],
            "AO_TEST_STATE": str(self.state),
            "AO_WEB_LOGIN_TOKEN": "launcher-test",
            "AO_WEB_NO_PASSWORD": "",
            "AO_WEB_PUBLIC_URL": "",
            "AO_WEB_SESSION_SECRET": "local-web-test-secret",
            "AO_API_KEY": "unused-cloud-test-key",
            "AO_PORT": "3001",
            "AO_DATA_DIR": str(self.state / "data"),
            "AO_WEB_LISTEN": "127.0.0.1:8080",
            "AO_TELEMETRY_REMOTE": "posthog",
            "AO_WEB_PI_AUTO_APPROVE": "0",
            "AO_WEB_DEFAULT_AGENT": "",
            "AO_AGENT": "",
            "AO_WEB_CODEX_APPROVAL_MODE": "",
            "AO_WEB_ORCHESTRATOR_AGENT": "",
            "AO_WEB_ORCHESTRATOR_MODEL": "",
            "AO_WEB_ORCHESTRATOR_EFFORT": "",
            "AO_WEB_ORCHESTRATOR_RULES": "",
            "AO_WEB_WORKER_AGENT": "",
            "AO_WEB_WORKER_MODEL": "",
            "AO_WEB_WORKER_EFFORT": "",
            "AO_WEB_REVIEWER_AGENT": "",
            "AO_WEB_REVIEWER_MODEL": "",
            "AO_WEB_REVIEWER_EFFORT": "",
            "PI_CODING_AGENT_DIR": str(self.state / "pi-agent"),
        }
        self.trust_extension = self.state / "pi-agent" / "extensions" / "ao-web-project-trust.ts"

    def launch(self, *args, **env):
        effective_env = {**self.env, **env}
        effective_env = {key: value for key, value in effective_env.items() if value is not None}
        process = subprocess.Popen(
            ["/bin/bash", str(LAUNCHER), *args],
            env=effective_env,
            cwd=self.state,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
        )
        self.addCleanup(self.stop_process, process)
        return process

    def existing_daemon(self, **status):
        process = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)"],
                                   start_new_session=True)
        self.addCleanup(self.stop_process, process)
        probe_dir = str((self.state / "data").resolve())
        state = self.state

        class ProbeHandler(BaseHTTPRequestHandler):
            def do_GET(self):
                if self.path != "/readyz":
                    self.send_error(404)
                    return
                response = {"status": "ready", "service": "agent-orchestrator-daemon",
                            "pid": process.pid, "workingDirectory": probe_dir}
                override = state / "probe.json"
                if override.exists():
                    settings = json.loads(override.read_text())
                    response.update(settings.get("body", {}))
                    status_code = settings.get("httpStatus", 200)
                    payload = settings.get("raw", json.dumps(response)).encode()
                else:
                    status_code = 200
                    payload = json.dumps(response).encode()
                try:
                    time.sleep(settings.get("headerDelay", 0) if override.exists() else 0)
                    self.send_response(status_code)
                    self.send_header("Content-Type", "application/json")
                    if status_code == 302:
                        self.send_header("Location", "http://127.0.0.1:1/readyz")
                    self.send_header("Content-Length", str(len(payload)))
                    self.end_headers()
                    chunk_size = settings.get("chunkSize", len(payload)) if override.exists() else len(payload)
                    for offset in range(0, len(payload), chunk_size):
                        self.wfile.write(payload[offset:offset + chunk_size])
                        self.wfile.flush()
                        if offset + chunk_size < len(payload):
                            time.sleep(settings.get("chunkDelay", 0) if override.exists() else 0)
                except OSError:
                    pass

            def log_message(self, *_args):
                pass

        server = ThreadingHTTPServer(("127.0.0.1", 0), ProbeHandler)
        self.existing_port = server.server_address[1]
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(lambda: (server.shutdown(), server.server_close(), thread.join(timeout=2)))
        record = {"state": "ready", "pid": process.pid, "port": self.existing_port,
                  "dataDir": str((self.state / "data").resolve()),
                  "health": "ok", "ready": "ready"}
        record.update(status)
        (self.state / "existing.json").write_text(json.dumps(record))
        return process

    def stop_process(self, process):
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                os.killpg(process.pid, signal.SIGKILL)
                process.wait()
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass

    def wait_for_marker(self, name):
        marker = self.state / name
        deadline = time.monotonic() + 5
        while time.monotonic() < deadline:
            if marker.is_file():
                return json.loads(marker.read_text())
            time.sleep(0.05)
        self.fail(f"{marker.name} was not written")

    def test_terminate_stops_both_and_uses_selected_ports(self):
        process = self.launch("--foreground", "--port", "3002", "--web-port", "8090")
        web = self.wait_for_marker("ao-web.json")
        ao = json.loads((self.state / "ao.json").read_text())
        self.assertEqual(ao["port"], 3002)
        self.assertEqual(ao["telemetry"], "off")
        self.assertFalse(ao["hasWebToken"])
        self.assertFalse(ao["hasWebSecret"])
        self.assertFalse(ao["hasCloudKey"])
        self.assertEqual(ao["updates"], "off")
        self.assertEqual(ao["piApprove"], "0")
        self.assertFalse(self.trust_extension.exists())
        self.assertTrue(web["hasWebToken"])
        self.assertNotEqual(web["noPassword"], "1")
        self.assertEqual(web["listen"], "127.0.0.1:8090")
        self.assertEqual(web["ao"], "http://127.0.0.1:3002")
        self.assertEqual(ao["defaultAgent"], "pi")
        self.assertEqual(web["defaultAgent"], "pi")
        process.terminate()
        self.assertEqual(process.wait(timeout=5), 143)
        self.assertTrue((self.state / "ao.stopped").exists())
        self.assertTrue((self.state / "ao-web.stopped").exists())

    def test_no_password_only_applies_to_web(self):
        self.launch("--foreground", "--no-password", "--web-port", "8090", AO_WEB_LOGIN_TOKEN=None)
        web = self.wait_for_marker("ao-web.json")
        self.assertEqual(web["listen"], "127.0.0.1:8090")
        self.assertEqual(web["noPassword"], "1")
        self.assertFalse(web["hasWebToken"])
        self.assertIsNone(self.wait_for_marker("ao.json")["noPassword"])

    def test_no_password_environment_when_reusing_daemon(self):
        existing = self.existing_daemon()
        self.launch("serve", "--foreground", "--reuse-existing", AO_PORT=None, AO_WEB_NO_PASSWORD="1")
        web = self.wait_for_marker("ao-web.json")
        self.assertEqual(web["noPassword"], "1")
        self.assertFalse(web["hasWebToken"])
        self.assertIsNone(existing.poll())

    def test_no_password_rejects_public_listeners_before_starting_ao(self):
        for env in ({"AO_WEB_LISTEN": "0.0.0.0:8080"}, {"AO_WEB_LISTEN": "[::]:8080"},
                    {"AO_WEB_PUBLIC_URL": "https://example.com"}):
            with self.subTest(env=env):
                process = self.launch("--foreground", "--no-password", **env)
                self.assertNotEqual(process.wait(timeout=5), 0)
                self.assertFalse((self.state / "ao.json").exists())
                self.assertFalse((self.state / "ao-web.json").exists())

    def test_foreground_agent_option_configures_daemon_and_web(self):
        self.launch("--foreground", "--agent", "codex", AO_WEB_DEFAULT_AGENT="opencode")
        web = self.wait_for_marker("ao-web.json")
        ao = json.loads((self.state / "ao.json").read_text())
        self.assertEqual(web["defaultAgent"], "codex")
        self.assertEqual(ao["defaultAgent"], "codex")

    def test_foreground_orchestrator_defaults(self):
        self.launch("--foreground", "--agent", "pi", "--orchestrator-agent", "codex",
                    "--orchestrator-model=gpt-5.4", "--orchestrator-effort", "high")
        web = self.wait_for_marker("ao-web.json")
        self.assertEqual(web["defaultAgent"], "pi")
        self.assertEqual(web["orchestratorAgent"], "codex")
        self.assertEqual(web["orchestratorModel"], "gpt-5.4")
        self.assertEqual(web["orchestratorEffort"], "high")

    def test_foreground_orchestrator_rules_are_passed_as_literal_text(self):
        rules = "优先采用最简单的实现。\n确保充分测试。"
        self.launch("--foreground", "--agent", "codex", "--orchestrator-rules", rules)
        web = self.wait_for_marker("ao-web.json")
        self.assertEqual(web["orchestratorRules"], rules)

    def test_invalid_orchestrator_agent_does_not_start_services(self):
        process = self.launch("--foreground", "--orchestrator-agent", "cursor")
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao.json").exists())

    def test_foreground_independent_worker_and_reviewer_defaults(self):
        self.launch("--foreground", "--agent", "codex",
                    "--worker-agent", "pi", "--worker-model", "provider/worker", "--worker-effort=medium",
                    "--reviewer-agent=opencode", "--reviewer-model", "provider/reviewer", "--reviewer-effort", "low")
        web = self.wait_for_marker("ao-web.json")
        self.assertEqual(web["defaultAgent"], "codex")
        self.assertEqual(web["workerAgent"], "pi")
        self.assertEqual(web["workerModel"], "provider/worker")
        self.assertEqual(web["workerEffort"], "medium")
        self.assertEqual(web["reviewerAgent"], "opencode")
        self.assertEqual(web["reviewerModel"], "provider/reviewer")
        self.assertEqual(web["reviewerEffort"], "low")

    def test_foreground_codex_approval_options(self):
        for flag, expected in [("--approve-for-me", "auto"), ("--ask-for-approval", "accept-edits"), ("--full-access", "default")]:
            with self.subTest(flag=flag):
                process = self.launch("--foreground", "--agent", "codex", flag)
                web = self.wait_for_marker("ao-web.json")
                self.assertEqual(web["codexApprovalMode"], expected)
                process.terminate()
                self.assertEqual(process.wait(timeout=5), 143)
                (self.state / "ao-web.json").unlink()
                (self.state / "ao.json").unlink()

    def test_conflicting_codex_approval_options_are_rejected(self):
        process = self.launch("--foreground", "--agent", "codex", "--approve-for-me", "--full-access")
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao.json").exists())
    def test_serve_agent_option_is_consumed(self):
        process = self.launch("serve", "--agent=codex", "--port", "3002", AO_TEST_DIRECT="1")
        self.assertEqual(process.wait(timeout=5), 0)
        record = json.loads((self.state / "direct.json").read_text())
        self.assertEqual(record["args"], ["serve", "--port", "3002"])
        self.assertEqual(record["defaultAgent"], "codex")

    def test_agent_environment_configures_daemon_mode(self):
        process = self.launch(AO_TEST_DIRECT="1", AO_WEB_DEFAULT_AGENT="opencode")
        self.assertEqual(process.wait(timeout=5), 0)
        record = json.loads((self.state / "direct.json").read_text())
        self.assertEqual(record["defaultAgent"], "opencode")

    def test_invalid_agent_does_not_start_services(self):
        process = self.launch("--foreground", "--agent", "cursor")
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao.json").exists())
        self.assertFalse((self.state / "ao-web.json").exists())

    def test_background_and_daemon_modes_do_not_inherit_web_or_cloud_secrets(self):
        for args, expected in [(["serve"], ["serve"]), ([], ["daemon"])]:
            process = self.launch(*args, AO_TEST_DIRECT="1")
            self.assertEqual(process.wait(timeout=5), 0)
            record = json.loads((self.state / "direct.json").read_text())
            self.assertEqual(record["args"], expected)
            self.assertFalse(record["hasWebToken"])
            self.assertFalse(record["hasWebSecret"])
            self.assertFalse(record["hasCloudKey"])
            self.assertEqual(record["updates"], "off")
            self.assertEqual(record["piApprove"], "0")
            self.assertFalse(self.trust_extension.exists())

    def test_mobile_pairing_guard_uses_effective_cli_and_environment_paths(self):
        fixtures = [
            (["serve", "--data-dir", "relative/paired"], "relative/paired"),
            (["--data-dir=~/paired"], "~/paired"),
            (["--data-dir", str(self.state / "absolute-paired")], str(self.state / "absolute-paired")),
            ([], "relative-env-paired"),
        ]
        for args, path in fixtures:
            with self.subTest(args=args, path=path):
                data = Path(path)
                if not data.is_absolute():
                    data = self.state / data
                mobile = data / "mobile"
                mobile.mkdir(parents=True, exist_ok=True)
                (mobile / "push-devices.json").write_text(
                    json.dumps({"devices": [{"installId": "synthetic", "token": "synthetic-secret"}]}),
                    encoding="utf-8",
                )
                override = {"AO_TEST_DIRECT": "1"}
                if args == []:
                    override["AO_DATA_DIR"] = path
                process = self.launch(*args, **override)
                self.assertNotEqual(process.wait(timeout=5), 0)
                self.assertFalse((self.state / "direct.json").exists())
                self.assertFalse((self.state / "ao.json").exists())

    def test_foreground_pi_approve_installs_extension_and_enables_ao(self):
        self.launch("--foreground", "--pi-approve")
        self.wait_for_marker("ao-web.json")
        ao = json.loads((self.state / "ao.json").read_text())
        self.assertEqual(ao["piApprove"], "1")
        self.assertEqual(self.trust_extension.read_bytes(),
                         LAUNCHER.with_name("ao-web-project-trust.ts").read_bytes())

    def test_serve_pi_approve_is_idempotent_and_consumes_option(self):
        for _ in range(2):
            process = self.launch("serve", "--pi-approve", "--port", "3002", AO_TEST_DIRECT="1")
            self.assertEqual(process.wait(timeout=5), 0)
            record = json.loads((self.state / "direct.json").read_text())
            self.assertEqual(record["args"], ["serve", "--port", "3002"])
            self.assertEqual(record["piApprove"], "1")
            self.assertEqual(self.trust_extension.read_bytes(),
                             LAUNCHER.with_name("ao-web-project-trust.ts").read_bytes())

    def test_pi_approve_environment_works_in_daemon_mode(self):
        process = self.launch(AO_TEST_DIRECT="1", AO_WEB_PI_AUTO_APPROVE="1")
        self.assertEqual(process.wait(timeout=5), 0)
        self.assertTrue(self.trust_extension.is_file())
        record = json.loads((self.state / "direct.json").read_text())
        self.assertEqual(record["piApprove"], "1")

    def test_serve_pi_approve_requires_daemon_restart(self):
        process = self.launch("serve", "--pi-approve", AO_TEST_DIRECT="1", AO_TEST_EXISTING="1")
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse(self.trust_extension.exists())
        self.assertFalse((self.state / "direct.json").exists())

    def test_pi_approve_does_not_overwrite_modified_extension(self):
        self.trust_extension.parent.mkdir(parents=True)
        self.trust_extension.write_text("custom extension")
        process = self.launch("serve", "--pi-approve", AO_TEST_DIRECT="1")
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertEqual(self.trust_extension.read_text(), "custom extension")
        self.assertFalse((self.state / "direct.json").exists())

    def test_interrupt_stops_both_for_serve_alias(self):
        process = self.launch("serve", "--foreground", AO_PORT="3003", AO_WEB_LISTEN="0.0.0.0:8100")
        web = self.wait_for_marker("ao-web.json")
        self.assertEqual(web["listen"], "0.0.0.0:8100")
        self.assertEqual(web["ao"], "http://127.0.0.1:3003")
        process.send_signal(signal.SIGINT)
        self.assertEqual(process.wait(timeout=5), 130)
        self.assertTrue((self.state / "ao.stopped").exists())
        self.assertTrue((self.state / "ao-web.stopped").exists())

    def test_existing_ao_is_left_alone(self):
        process = self.launch("--foreground", AO_TEST_EXISTING="1")
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao.json").exists())
        self.assertFalse((self.state / "ao-web.json").exists())

    def test_reuse_existing_autodetects_port_and_stops_web_only(self):
        existing = self.existing_daemon()
        process = self.launch("--foreground", "--reuse-existing", AO_PORT=None)
        web = self.wait_for_marker("ao-web.json")
        self.assertEqual(web["ao"], f"http://127.0.0.1:{self.existing_port}")
        self.assertFalse((self.state / "ao.json").exists())
        process.terminate()
        self.assertEqual(process.wait(timeout=5), 143)
        self.assertIsNone(existing.poll())
        self.assertTrue((self.state / "ao-web.stopped").exists())
        self.assertFalse((self.state / "ao.stopped").exists())

    def test_reuse_existing_serve_alias_and_matching_explicit_port(self):
        existing = self.existing_daemon()
        process = self.launch("serve", "--foreground", "--reuse-existing", "--port", str(self.existing_port))
        self.assertEqual(self.wait_for_marker("ao-web.json")["ao"], f"http://127.0.0.1:{self.existing_port}")
        process.send_signal(signal.SIGINT)
        self.assertEqual(process.wait(timeout=5), 130)
        self.assertIsNone(existing.poll())

    def test_reuse_existing_rejects_port_data_state_pid_and_malformed_status(self):
        existing = self.existing_daemon()
        good = json.loads((self.state / "existing.json").read_text())
        variants = [
            ({}, {"AO_PORT": "3001"}),
            ({"dataDir": str(self.state / "elsewhere")}, {"AO_PORT": None}),
            ({"state": "unhealthy"}, {"AO_PORT": None}),
            ({"pid": 99999999}, {"AO_PORT": None}),
            ({"port": str(self.existing_port)}, {"AO_PORT": None}),
            ({"health": "bad"}, {"AO_PORT": None}),
        ]
        for changes, env in variants:
            with self.subTest(changes=changes):
                (self.state / "existing.json").write_text(json.dumps({**good, **changes}))
                process = self.launch("--foreground", "--reuse-existing", **env)
                self.assertNotEqual(process.wait(timeout=5), 0)
                self.assertFalse((self.state / "ao-web.json").exists())
                self.assertIsNone(existing.poll())
        (self.state / "existing.json").write_text("{bad json")
        process = self.launch("--foreground", "--reuse-existing", AO_PORT=None)
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao-web.json").exists())

    def test_reuse_existing_rejects_run_file_pointing_to_other_data_dir(self):
        existing = self.existing_daemon()
        other = self.state / "other-data"
        other.mkdir()
        status = json.loads((self.state / "existing.json").read_text())
        status["dataDir"] = str(other)
        (self.state / "existing.json").write_text(json.dumps(status))
        process = self.launch("--foreground", "--reuse-existing", AO_DATA_DIR=str(other),
                              AO_RUN_FILE=str(self.state / "running.json"), AO_PORT=None)
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao-web.json").exists())
        self.assertIsNone(existing.poll())

    def test_reuse_existing_accepts_canonical_symlink_to_data_dir(self):
        existing = self.existing_daemon()
        alias = self.state / "data-alias"
        alias.symlink_to(self.state / "data", target_is_directory=True)
        process = self.launch("--foreground", "--reuse-existing", AO_DATA_DIR=str(alias), AO_PORT=None)
        self.assertEqual(self.wait_for_marker("ao-web.json")["ao"], f"http://127.0.0.1:{self.existing_port}")
        process.terminate()
        self.assertEqual(process.wait(timeout=5), 143)
        self.assertIsNone(existing.poll())

    def test_reuse_existing_rejects_invalid_daemon_probes(self):
        existing = self.existing_daemon()
        cases = [
            {"body": {"service": "wrong-service"}},
            {"body": {"pid": existing.pid + 1}},
            {"body": {"workingDirectory": str(self.state / "other-data")}},
            {"body": {"workingDirectory": ""}},
            {"body": {"status": "starting"}},
            {"raw": json.dumps({"status": "ready", "pid": existing.pid,
                                "workingDirectory": str(self.state / "data")})},
            {"raw": json.dumps({"status": "ready", "service": "agent-orchestrator-daemon",
                                "pid": existing.pid})},
            {"raw": json.dumps({"status": "ready", "service": "agent-orchestrator-daemon",
                                "workingDirectory": str(self.state / "data")})},
            {"raw": "not-json"},
            {"raw": "x" * ((64 << 10) + 1)},
            {"httpStatus": 302},
        ]
        for settings in cases:
            with self.subTest(settings=str(settings)[:80]):
                (self.state / "probe.json").write_text(json.dumps(settings))
                process = self.launch("--foreground", "--reuse-existing", AO_PORT=None)
                self.assertNotEqual(process.wait(timeout=5), 0)
                self.assertFalse((self.state / "ao-web.json").exists())
                self.assertIsNone(existing.poll())

    def test_reuse_existing_probe_has_total_deadline(self):
        existing = self.existing_daemon()
        for settings in ({"chunkSize": 25, "chunkDelay": 0.6}, {"headerDelay": 3.0}):
            with self.subTest(settings=settings):
                (self.state / "probe.json").write_text(json.dumps(settings))
                started = time.monotonic()
                process = self.launch("--foreground", "--reuse-existing", AO_PORT=None)
                self.assertNotEqual(process.wait(timeout=5), 0)
                self.assertLess(time.monotonic() - started, 3.5)
                self.assertFalse((self.state / "ao-web.json").exists())
                self.assertIsNone(existing.poll())

    def test_reuse_existing_rechecks_daemon_probe_after_build(self):
        existing = self.existing_daemon()
        (self.state / "build.pause").touch()
        process = self.launch("--foreground", "--reuse-existing", AO_TEST_BUILD_PAUSE="1", AO_PORT=None)
        deadline = time.monotonic() + 5
        while not (self.state / "build.started").exists() and time.monotonic() < deadline:
            time.sleep(0.05)
        self.assertTrue((self.state / "build.started").exists())
        (self.state / "probe.json").write_text(json.dumps({"body": {"service": "wrong-service"}}))
        (self.state / "build.pause").unlink()
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao-web.json").exists())
        self.assertIsNone(existing.poll())

    def test_reuse_existing_rechecks_after_build(self):
        existing = self.existing_daemon()
        (self.state / "build.pause").touch()
        process = self.launch("--foreground", "--reuse-existing", AO_TEST_BUILD_PAUSE="1", AO_PORT=None)
        deadline = time.monotonic() + 5
        while not (self.state / "build.started").exists() and time.monotonic() < deadline:
            time.sleep(0.05)
        self.assertTrue((self.state / "build.started").exists())
        record = json.loads((self.state / "existing.json").read_text())
        record["pid"] = existing.pid + 1
        (self.state / "existing.json").write_text(json.dumps(record))
        (self.state / "build.pause").unlink()
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao-web.json").exists())
        self.assertIsNone(existing.poll())

    def test_reuse_existing_web_failure_and_pi_approval_do_not_touch_daemon(self):
        existing = self.existing_daemon()
        process = self.launch("--foreground", "--reuse-existing", AO_TEST_WEB_FAIL="1", AO_PORT=None)
        self.assertEqual(process.wait(timeout=5), 23)
        self.assertIsNone(existing.poll())
        (self.state / "ao-web.json").unlink()
        process = self.launch("--foreground", "--reuse-existing", "--pi-approve", AO_PORT=None)
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse(self.trust_extension.exists())
        self.assertFalse((self.state / "ao-web.json").exists())
        self.assertIsNone(existing.poll())

    def test_reuse_existing_build_failure_leaves_daemon_running(self):
        existing = self.existing_daemon()
        process = self.launch("--foreground", "--reuse-existing", AO_TEST_BUILD_FAIL="1", AO_PORT=None)
        self.assertEqual(process.wait(timeout=5), 19)
        self.assertIsNone(existing.poll())
        self.assertFalse((self.state / "ao-web.json").exists())

    def test_reuse_existing_keeps_mobile_pairing_guard(self):
        existing = self.existing_daemon()
        mobile = self.state / "data" / "mobile"
        mobile.mkdir(parents=True)
        (mobile / "push-devices.json").write_text(
            json.dumps({"devices": [{"installId": "synthetic", "token": "synthetic-secret"}]}))
        process = self.launch("--foreground", "--reuse-existing", AO_PORT=None)
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertIsNone(existing.poll())
        self.assertFalse((self.state / "ao-web.json").exists())

    def test_reuse_existing_stopped_starts_both(self):
        process = self.launch("--foreground", "--reuse-existing")
        self.wait_for_marker("ao-web.json")
        self.assertTrue((self.state / "ao.json").exists())
        process.terminate()
        self.assertEqual(process.wait(timeout=5), 143)
        self.assertTrue((self.state / "ao.stopped").exists())

    def test_invalid_web_port_does_not_start_services(self):
        process = self.launch("--foreground", "--web-port", "65536")
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao.json").exists())
        self.assertFalse((self.state / "ao-web.json").exists())

    def test_web_failure_stops_ao(self):
        process = self.launch("--foreground", AO_TEST_WEB_FAIL="1")
        self.assertEqual(process.wait(timeout=5), 23)
        self.assertTrue((self.state / "ao.stopped").exists())

    def test_ao_failure_does_not_start_web(self):
        process = self.launch("--foreground", AO_TEST_AO_FAIL="1")
        self.assertNotEqual(process.wait(timeout=5), 0)
        self.assertFalse((self.state / "ao-web.json").exists())

    def test_stop_while_building_does_not_start_services(self):
        process = self.launch("--foreground", AO_TEST_BUILD_WAIT="1")
        self.wait_for_marker("build.json")
        process.terminate()
        self.assertEqual(process.wait(timeout=5), 143)
        self.assertTrue((self.state / "build.stopped").exists())
        self.assertFalse((self.state / "ao.json").exists())
        self.assertFalse((self.state / "ao-web.json").exists())


if __name__ == "__main__":
    unittest.main()
