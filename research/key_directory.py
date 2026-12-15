"""Serve the harness bot's public key from a local HTTPS directory."""

import argparse
import base64
import hashlib
import json
import ssl
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

DIRECTORY_PATH = "/.well-known/http-message-signatures-directory"
DIRECTORY_TYPE = "application/http-message-signatures-directory+json"



def directory_body(path: Path) -> bytes:
    key = json.loads(path.read_text())
    if not isinstance(key, dict) or key.get("kty") != "OKP" or key.get("crv") != "Ed25519" or "d" in key:
        raise ValueError("expected a public Ed25519 JWK")
    public = {name: key[name] for name in ("crv", "kty", "x")}
    encoded = public["x"]
    raw = base64.b64decode(encoded + "=", altchars=b"-_", validate=True)
    if len(raw) != 32 or base64.urlsafe_b64encode(raw).decode().rstrip("=") != encoded:
        raise ValueError("invalid Ed25519 public key")
    canonical = json.dumps(public, sort_keys=True, separators=(",", ":")).encode()
    public["kid"] = base64.urlsafe_b64encode(hashlib.sha256(canonical).digest()).decode().rstrip("=")
    if key.get("kid") != public["kid"]:
        raise ValueError("public JWK kid does not match its thumbprint")
    return json.dumps({"keys": [public]}).encode()


def serve(port: int, cert: Path, tls_key: Path, body: bytes) -> None:
    class Handler(BaseHTTPRequestHandler):
        def do_GET(self) -> None:  # noqa: N802
            if self.path != DIRECTORY_PATH:
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Type", DIRECTORY_TYPE)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(cert, tls_key)
    with ThreadingHTTPServer(("127.0.0.1", port), Handler) as server:
        server.socket = context.wrap_socket(server.socket, server_side=True)
        print(f"Key directory at https://127.0.0.1:{server.server_port}{DIRECTORY_PATH}", flush=True)
        server.serve_forever()


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=8443)
    parser.add_argument("--cert", type=Path, required=True)
    parser.add_argument("--tls-key", type=Path, required=True)
    parser.add_argument("--public-key", type=Path, required=True)
    args = parser.parse_args()
    try:
        serve(args.port, args.cert, args.tls_key, directory_body(args.public_key))
    except (OSError, ValueError, KeyError) as error:
        parser.exit(1, f"key directory: {error}\n")
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
