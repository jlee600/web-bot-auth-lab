"""Run the local experiment with a temporary Redis instance."""
import argparse
import pathlib
import socket
import subprocess
import tempfile
import time

root = pathlib.Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument("mode", choices=("demo", "bench"))
parser.add_argument("--rates", default="150", help="comma-separated offered requests per second")
parser.add_argument("--rounds", type=int, default=3, help="benchmark rounds per rate")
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
            command.extend(["-rates", args.rates, "-rounds", str(args.rounds)])
        subprocess.run(command, check=True)
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait()
