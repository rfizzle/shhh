"""A Harbor installed agent that runs shhh's headless coding agent.

Harbor (https://harborframework.com) runs Terminal-Bench: it starts each
task's container, hands an agent the task's instruction, and then runs the
task's own verifier in the same container. This adapter is the agent half.
It copies a linux shhh binary built from this checkout into the container
(build.sh), writes shhh's configuration there, and runs

    shhh code -p --output jsonl --max-rounds 150 --yes --provider P --model M --disposable

on the instruction in the task's working directory. The README beside this
file is the procedure and says why each flag is what it is.

It is loaded by import path, with this directory on PYTHONPATH:

    PYTHONPATH=bench/terminal-bench harbor run -a shhh_agent:ShhhAgent ...

Nothing secret is written into the repository or into an image. The provider
key is read from the host environment by name when the trial runs and handed
to the one exec that runs shhh; the gateway profile is copied from a path on
the host, and a profile holding a literal key is refused.
"""

from __future__ import annotations

import json
import os
import shlex
import tempfile
import time
import tomllib
from pathlib import Path, PurePosixPath
from typing import Any
from urllib.parse import urlparse

from pydantic import Field

from harbor.agents.installed.base import BaseInstalledAgent, with_prompt_template
from harbor.agents.options import InstalledAgentOptions
from harbor.environments.base import BaseEnvironment
from harbor.models.agent.context import AgentContext
from shhh_collect import EXIT, FAKE_LOG, OBSERVE, STDERR, STREAM, WALL, summarise

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
DEFAULT_BIN_DIR = ROOT / ".cache" / "terminal-bench" / "bin"
FAKE_PROVIDER = ROOT / "scripts" / "tui" / "fakeprovider.py"

# Everything shhh keeps inside the container lives under one directory that
# is not the task's: its binary, its configuration and its store. The XDG
# variables point shhh there without moving HOME, which the task's own
# commands may depend on.
REMOTE = PurePosixPath("/installed-agent/shhh")
REMOTE_BIN = REMOTE / "bin" / "shhh"
REMOTE_CONFIG = REMOTE / "config"
REMOTE_DATA = REMOTE / "data"
REMOTE_CACHE = REMOTE / "cache"
REMOTE_INSTRUCTION = REMOTE / "instruction.md"

# What the run leaves in /logs/agent, which Harbor mounts from the trial
# directory on the host, so each file survives the container. The names and
# their reading live in shhh_collect, which needs no Harbor to run.

# shhh's environment mask takes variables with these suffixes out of every
# command the model runs (docs/capabilities/secrets.md). A key under any other
# name would be readable by the agent's own commands, so it is refused.
MASKED_SUFFIXES = ("_KEY", "_SECRET", "_TOKEN")

# A header that carries a credential in a profile is a literal key by another
# name; such a profile is refused like one with `api_key`.
SECRET_HEADERS = ("authorization", "api-key", "x-api-key", "proxy-authorization")

SCRIPTED_PROVIDER = "openai-compatible"
SCRIPTED_MODEL = "scripted-model"


class ShhhOptions(InstalledAgentOptions):
    """What `--ak name=value` may set. Every field has a stated default."""

    bin_dir: str | None = Field(
        default=None,
        description="Host directory holding shhh-linux-amd64 and shhh-linux-arm64 "
        "(default: .cache/terminal-bench/bin in this checkout, where build.sh writes).",
    )
    profile: str | None = Field(
        default=None,
        description="Host path of a gateway profile file (providers.toml form) to copy "
        "into the container. Refused if it holds a literal key.",
    )
    provider: str | None = Field(
        default=None,
        description="Provider name for --provider. Default: the profile's name when "
        "the profile file holds exactly one.",
    )
    key_env: str | None = Field(
        default=None,
        description="Name of the host environment variable holding the provider key. "
        "Default: every api_key_env the profile names.",
    )
    max_rounds: int = Field(default=150, description="--max-rounds for the run.")
    disposable: bool = Field(
        default=True,
        description="Pass --disposable: the task container is the containment, so "
        "commands the safety rules flag are answered by --yes and the working scope "
        "is the whole filesystem. A force push, `shhh trust`, the targets no session "
        "destroys, the deny mask, shhh's own files and what trust covers stay refused.",
    )
    add_dirs: str = Field(
        default="",
        description="Comma-separated directories passed as --add-dir, widening the "
        "working scope beyond the task's working directory.",
    )
    cost_cap_cents: int = Field(
        default=500, description="provider.cost_cap_cents written into the container."
    )
    cost_warning_cents: int = Field(
        default=400,
        description="provider.cost_warning_cents written into the container.",
    )
    grace_sec: int = Field(
        default=90,
        description="Seconds before the task's agent timeout at which shhh is "
        "interrupted, so it saves its conversation and its record is exported.",
    )
    scripted_replies: str | None = Field(
        default=None,
        description="Host path of a replies file for scripts/tui/fakeprovider.py. "
        "When set, the run talks to that scripted model inside the container "
        "instead of a provider, at no cost.",
    )


class ShhhAgent(BaseInstalledAgent):
    options_model = ShhhOptions

    def __init__(self, *args: Any, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        # Every refusal the inputs can earn (a literal key, a key name the
        # mask would not hide, no cap, no provider or model) is raised here,
        # before Harbor starts a container.
        self._config_toml()
        self._key_names()

    @staticmethod
    def name() -> str:
        return "shhh"

    def get_version_command(self) -> str | None:
        return f"{REMOTE_BIN} --version"

    def parse_version(self, stdout: str) -> str:
        # "  shhh v0.23.6-178-g976a16b1b · linux/amd64"
        words = stdout.split()
        return words[1] if len(words) > 1 else stdout.strip()

    # ----- host-side reading of the inputs -------------------------------

    @property
    def _opts(self) -> ShhhOptions:
        assert isinstance(self.options, ShhhOptions)
        return self.options

    def _scripted(self) -> bool:
        return self._opts.scripted_replies is not None

    def _profile(self) -> tuple[Path, dict[str, Any], list[dict[str, Any]]] | None:
        """The profile file, parsed, with its blocks. None when there is none."""
        if self._opts.profile is None:
            return None
        path = Path(self._opts.profile).expanduser()
        doc = tomllib.loads(path.read_text())
        blocks = doc.get("provider")
        if isinstance(blocks, list):
            profiles = [b for b in blocks if isinstance(b, dict)]
        else:
            profiles = [doc]
        for p in profiles:
            for block in [p, *p.get("endpoint", [])]:
                if "api_key" in block:
                    raise ValueError(
                        f"{path}: profile {p.get('name', '?')!r} holds a literal api_key; "
                        "use api_key_env so the key travels by name, not in a file"
                    )
                for header in (block.get("headers") or {}):
                    if header.lower() in SECRET_HEADERS:
                        raise ValueError(
                            f"{path}: profile {p.get('name', '?')!r} sets the {header} "
                            "header, which carries a credential; refusing to copy it"
                        )
        return path, doc, profiles

    def _profile_key_names(self) -> list[str]:
        """Every api_key_env the selected profile names, endpoints included."""
        names: list[str] = []
        prof = self._profile()
        if prof is None:
            return names
        provider = self._provider_name()
        for p in prof[2]:
            if p.get("name") != provider:
                continue
            for block in [p, *p.get("endpoint", [])]:
                name = block.get("api_key_env")
                if name and name not in names:
                    names.append(name)
        return names

    def _provider_name(self) -> str:
        if self._scripted() and self._opts.profile is None:
            return SCRIPTED_PROVIDER
        if self._opts.provider:
            return self._opts.provider
        prof = self._profile()
        if prof is not None:
            _, _, profiles = prof
            if len(profiles) == 1 and profiles[0].get("name"):
                return str(profiles[0]["name"])
        raise ValueError("say which provider: --ak provider=<name>, or a profile file with one profile")

    def _key_names(self) -> list[str]:
        if self._scripted():
            return []
        names = [self._opts.key_env] if self._opts.key_env else self._profile_key_names()
        for name in names:
            if not name.endswith(MASKED_SUFFIXES):
                raise ValueError(
                    f"key variable {name} does not end in {', '.join(MASKED_SUFFIXES)}; "
                    "shhh masks only those from the agent's commands, so this key "
                    "would be readable inside the task"
                )
        return names

    def _model(self) -> str:
        if self._scripted() and self._opts.profile is None:
            return SCRIPTED_MODEL
        if not self.model_name:
            raise ValueError("say which model: harbor run -m <model>")
        return self.model_name

    def _config_toml(self) -> str:
        cap = self._opts.cost_cap_cents
        if not self._scripted() and cap <= 0:
            raise ValueError("cost_cap_cents must be above 0 for a run that spends")
        lines = [
            "# Written by bench/terminal-bench/shhh_agent.py for one trial.",
            "[provider]",
            f"default = {json.dumps(self._provider_name())}",
            f"code_model = {json.dumps(self._model())}",
            f"cost_cap_cents = {cap}",
            f"cost_warning_cents = {self._opts.cost_warning_cents}",
            "",
            "# The task container is the containment; nothing nests inside it.",
            "[sandbox]",
            "require = false",
            "",
        ]
        return "\n".join(lines)

    def _shhh_env(self) -> dict[str, str]:
        env = {
            "XDG_CONFIG_HOME": str(REMOTE_CONFIG),
            "XDG_DATA_HOME": str(REMOTE_DATA),
            "XDG_CACHE_HOME": str(REMOTE_CACHE),
        }
        for name in self._key_names():
            value = os.environ.get(name)
            if value:
                env[name] = value
            else:
                self.logger.warning(f"{name} is not set on the host; shhh will start without a key")
        return env

    # ----- container setup -----------------------------------------------

    async def _upload_text(self, environment: BaseEnvironment, text: str, remote: PurePosixPath) -> None:
        with tempfile.TemporaryDirectory(prefix="shhh-bench-") as tmp:
            local = Path(tmp) / remote.name
            local.write_text(text)
            await environment.upload_file(local, str(remote))

    async def install(self, environment: BaseEnvironment) -> None:
        arch = (await self.exec_as_root(environment, command="uname -m")).stdout.strip()
        goarch = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(arch)
        if goarch is None:
            raise ValueError(f"no shhh build for container architecture {arch!r}")
        bin_dir = Path(self._opts.bin_dir).expanduser() if self._opts.bin_dir else DEFAULT_BIN_DIR
        binary = bin_dir / f"shhh-linux-{goarch}"
        if not binary.is_file():
            raise FileNotFoundError(f"{binary} is missing; run bench/terminal-bench/build.sh")
        await self.exec_as_root(environment, command=f"mkdir -p {REMOTE_BIN.parent}")
        await environment.upload_file(binary, str(REMOTE_BIN))
        # A static Go binary still reads the system's CA bundle for HTTPS.
        certs = await environment.exec(
            command="test -s /etc/ssl/certs/ca-certificates.crt || test -s /etc/pki/tls/certs/ca-bundle.crt",
            user="root",
        )
        if certs.return_code != 0:
            await self.ensure_system_dependencies(environment, ("ca_certificates",))

    async def configure(self, environment: BaseEnvironment) -> None:
        user = environment.default_user
        dirs = " ".join(str(d) for d in (REMOTE_CONFIG / "shhh", REMOTE_DATA, REMOTE_CACHE))
        await self.exec_as_root(environment, command=f"mkdir -p {dirs} && chmod 755 {REMOTE_BIN}")
        await self._upload_text(environment, self._config_toml(), REMOTE_CONFIG / "shhh" / "config.toml")
        prof = self._profile()
        if prof is not None:
            path, doc, _ = prof
            target = (
                REMOTE_CONFIG / "shhh" / "providers.toml"
                if isinstance(doc.get("provider"), list)
                else REMOTE_CONFIG / "shhh" / "providers" / path.name
            )
            await self.exec_as_root(environment, command=f"mkdir -p {target.parent}")
            await environment.upload_file(path, str(target))
        if user is not None:
            await self.exec_as_root(environment, command=f"chown -R {shlex.quote(str(user))} {REMOTE}")
        if prof is not None:
            await self._check_priced(environment)

    async def _check_priced(self, environment: BaseEnvironment) -> None:
        """Refuse a model the cap cannot price.

        provider.cost_cap_cents stops priced spend; a model with no price is
        counted in tokens only and is never stopped by it
        (docs/capabilities/providers.md, "Spend can warn and stop"). The
        binary that will run is asked, inside the container, so the answer is
        the one the run will have.
        """
        env = {k: v for k, v in self._shhh_env().items() if k.startswith("XDG_")}
        result = await self.exec_as_agent(environment, command=f"{REMOTE_BIN} providers --json", env=env)
        doc = json.loads(result.stdout)
        provider, model = self._provider_name(), self._model()
        sources = [
            m.get("cost_source")
            for p in doc.get("profiles", [])
            if p.get("name") == provider
            for e in p.get("endpoints", [])
            for m in e.get("models", [])
            if m.get("id") == model
        ]
        if not sources:
            raise ValueError(
                f"model {model!r} is not declared in profile {provider!r}; declare it with "
                "its cost so provider.cost_cap_cents can stop the run"
            )
        if all(s == "unpriced" for s in sources):
            raise ValueError(f"model {model!r} has no price, so the spend cap cannot stop it")

    # ----- the run --------------------------------------------------------

    async def _task_timeout(self, environment: BaseEnvironment) -> float | None:
        """The task's own agent timeout, read from its task.toml on the host."""
        env_dir = getattr(environment, "environment_dir", None)
        if env_dir is None:
            return None
        task_toml = Path(env_dir).parent / "task.toml"
        try:
            return float(tomllib.loads(task_toml.read_text())["agent"]["timeout_sec"])
        except (OSError, KeyError, ValueError, TypeError):
            return None

    async def _start_scripted(self, environment: BaseEnvironment, env: dict[str, str]) -> None:
        """Start scripts/tui/fakeprovider.py inside the container.

        With no profile the run talks to it as the built-in
        openai-compatible provider. With a profile, the profile's base_url
        names the loopback port to serve on and the run goes through the
        profile, its declared prices and the spend cap, exactly as a paid run
        would, with every key variable it names set to a placeholder.
        """
        replies = Path(self._opts.scripted_replies or "").expanduser()
        port_wanted = 0
        prof = self._profile()
        if prof is not None:
            base = next(p for p in prof[2] if p.get("name") == self._provider_name()).get("base_url", "")
            url = urlparse(base)
            if url.hostname != "127.0.0.1" or url.port is None:
                raise ValueError("a scripted run's profile must point at http://127.0.0.1:<port>/v1")
            port_wanted = url.port
        await environment.upload_file(FAKE_PROVIDER, str(REMOTE / "fakeprovider.py"))
        await environment.upload_file(replies, str(REMOTE / "replies.txt"))
        logs = self.environment_logs_dir
        result = await self.exec_as_agent(
            environment,
            command=(
                f"cd {REMOTE} && (nohup python3 fakeprovider.py {port_wanted} replies.txt > port.txt "
                f"2> {logs / FAKE_LOG} &) && "
                "for i in $(seq 1 50); do grep -q '^port ' port.txt && break; sleep 0.2; done; "
                "sed -n 's/^port //p' port.txt"
            ),
        )
        port = result.stdout.strip()
        if not port.isdigit():
            raise RuntimeError(f"the scripted model did not start; see {FAKE_LOG}")
        if prof is None:
            env["SHHH_BASE_URL"] = f"http://127.0.0.1:{port}/v1"
            env["SHHH_API_KEY"] = "scripted"
        for name in self._profile_key_names():
            env[name] = "scripted"

    @with_prompt_template
    async def run(self, instruction: str, environment: BaseEnvironment, context: AgentContext) -> None:
        env = self._shhh_env()
        if self._scripted():
            await self._start_scripted(environment, env)
        await self._upload_text(environment, instruction, REMOTE_INSTRUCTION)

        flags = [
            "--output", "jsonl",
            "--max-rounds", str(self._opts.max_rounds),
            "--yes",
            "--provider", self._provider_name(),
            "--model", self._model(),
        ]
        if self._opts.disposable:
            flags.append("--disposable")
        for d in filter(None, (s.strip() for s in self._opts.add_dirs.split(","))):
            flags += ["--add-dir", d]
        shhh = f"{REMOTE_BIN} code -p {shlex.join(flags)}"
        timeout = await self._task_timeout(environment)
        if timeout is not None and timeout > self._opts.grace_sec:
            deadline = int(timeout - self._opts.grace_sec)
            # One SIGINT is shhh's own interrupt: the turn stops, the
            # conversation is saved and the exit is 3
            # (docs/capabilities/headless.md, "What a signal does to a run").
            shhh = f"if command -v timeout >/dev/null 2>&1; then timeout -s INT -k 30 {deadline} {shhh}; else {shhh}; fi"
        logs = self.environment_logs_dir
        # The instruction arrives on stdin, never in argv, so a command the
        # agent runs that matches on process names cannot match the run. The
        # exec always exits 0: shhh's own status is written to a file and
        # read back, so a refusal or a capped run is still graded rather
        # than classified by Harbor's error patterns and retried.
        command = (
            f"{{ {shhh} < {REMOTE_INSTRUCTION} > {logs / STREAM} 2> {logs / STDERR}; }}; "
            f"echo $? > {logs / EXIT}; "
            f"{REMOTE_BIN} observe export -o {logs / OBSERVE} 2>> {logs / STDERR}; "
            "exit 0"
        )
        started = time.monotonic()
        try:
            await self.exec_as_agent(environment, command=command, env=env)
        finally:
            (self.logs_dir / WALL).write_text(f"{time.monotonic() - started:.1f}\n")

    # ----- reading what it left -------------------------------------------

    def populate_context_post_run(self, context: AgentContext) -> None:
        # A reading that fails must not cost the trial its grade.
        try:
            summary = summarise(self.logs_dir)
        except Exception as exc:  # noqa: BLE001
            self.logger.warning(f"could not read shhh's run: {exc}")
            return
        context.n_input_tokens = summary.get("tokens_in")
        context.n_output_tokens = summary.get("tokens_out")
        context.n_cache_tokens = summary.get("tokens_cached")
        context.cost_usd = summary.get("cost_usd")
        context.metadata = {f"shhh_{k}": v for k, v in summary.items()}

