"""Run the local experiment with a temporary Redis instance."""
import argparse
import pathlib
import socket
import subprocess
import tempfile
import time

root = pathlib.Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument("mode", choices=("demo", "bench", "quota", "limiters", "replay", "reliability"))
parser.add_argument("--rates", default="150", help="comma-separated offered requests per second")
parser.add_argument("--rounds", type=int, default=3, help="benchmark rounds per rate")
parser.add_argument("--duration", type=int, default=2, help="measured seconds per round")
parser.add_argument("--warmup", type=int, default=0, help="warmup seconds per round")
parser.add_argument("--modes", default="direct,proxy,uncached,cached", help="comma-separated benchmark modes")
parser.add_argument("--profile-dir", help="new directory for diagnostic CPU profiles")
parser.add_argument("--no-rotation", action="store_true", help="skip the separate rotation run")
parser.add_argument("--attempts", type=int, default=200, help="requests per identity and replica in the quota check")
parser.add_argument("--bot-limit", type=int, default=100, help="signed bot quota per window")
parser.add_argument("--anonymous-limit", type=int, default=25, help="anonymous quota per window")
parser.add_argument("--window", type=int, default=3, help="quota window in seconds")
args = parser.parse_args()

with tempfile.TemporaryDirectory() as work:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    proc = subprocess.Popen(["redis-server", "--bind", "127.0.0.1", "--port", str(port),
                             "--dir", work, "--save", "", "--appendonly", "no"],
                            stdout=subprocess.DEVNULL)
    try:
        for _ in range(100):
            if proc.poll() is not None:
                raise RuntimeError("Redis failed to start")
            try:
                with socket.create_connection(("127.0.0.1", port), timeout=0.2):
                    break
            except OSError:
                time.sleep(0.05)
        else:
            raise RuntimeError("Redis did not become ready")

        command = [root / "bin/lab", "-mode", args.mode, "-redis", f"127.0.0.1:{port}"]
        if args.mode == "bench":
            command.extend(["-rates", args.rates, "-rounds", str(args.rounds),
                            "-duration", str(args.duration), "-warmup", str(args.warmup),
                            "-modes", args.modes, f"-rotation={'false' if args.no_rotation else 'true'}"])
            if args.profile_dir:
                command.extend(["-profile-dir", args.profile_dir])
        if args.mode in ("quota", "limiters", "replay"):
            command.extend(["-rounds", str(args.rounds), "-attempts", str(args.attempts),
                            "-bot-limit", str(args.bot_limit), "-anonymous-limit", str(args.anonymous_limit),
                            "-window", str(args.window)])
        subprocess.run(command, check=True)
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait()
