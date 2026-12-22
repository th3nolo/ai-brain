"""Offline multilingual embedding worker. Only a private local socket, no API tokens."""

import argparse
import hashlib
import json
import os
import signal
import socketserver
import stat
from pathlib import Path

os.environ["TOKENIZERS_PARALLELISM"] = "false"
os.environ["HF_HUB_OFFLINE"] = "1"

import numpy as np  # noqa: E402
import onnxruntime as ort  # noqa: E402
from tokenizers import Tokenizer  # noqa: E402

MODEL = "minilm-multi-e8f8c211-mean128-v1"
DIGESTS = {
    "model.onnx": "10f7a088420252b26caf819236ca2c9d2987afd0fc06fec7553b542a5655a05a",
    "tokenizer.json": "2c3387be76557bd40970cec13153b3bbf80407865484b209e655e5e4729076b8",
}


class Encoder:
    def __init__(self, root):
        for name, expected in DIGESTS.items():
            with (root / name).open("rb") as f:
                if hashlib.file_digest(f, "sha256").hexdigest() != expected:
                    raise ValueError(f"unexpected digest for {name}")
        self.tokenizer = Tokenizer.from_file(str(root / "tokenizer.json"))
        self.tokenizer.enable_truncation(max_length=128)
        self.tokenizer.enable_padding(pad_id=1, pad_token="<pad>")
        opts = ort.SessionOptions()
        opts.intra_op_num_threads = 2
        opts.inter_op_num_threads = 1
        self.session = ort.InferenceSession(
            str(root / "model.onnx"), opts, providers=["CPUExecutionProvider"]
        )

    def encode(self, texts):
        # Split long passages into token windows. Weight their means by
        # the number of non-padding tokens so the tail is not discarded.
        pooled = np.zeros((len(texts), 384), dtype=np.float64)
        windows = []
        for i, enc in enumerate(self.tokenizer.encode_batch(texts)):
            for part in [enc, *enc.overflowing]:
                windows.append((i, part.ids[: sum(part.attention_mask)]))
        for start in range(0, len(windows), 8):
            batch = windows[start : start + 8]
            tokens = np.full((len(batch), max(len(ids) for _, ids in batch)), 1, np.int64)
            mask = np.zeros_like(tokens)
            for j, (_, ids) in enumerate(batch):
                tokens[j, : len(ids)] = ids
                mask[j, : len(ids)] = 1
            (hidden,) = self.session.run(
                ["last_hidden_state"],
                {
                    "input_ids": tokens,
                    "attention_mask": mask,
                    "token_type_ids": np.zeros_like(tokens),
                },
            )
            for j, (i, ids) in enumerate(batch):
                pooled[i] += hidden[j, : len(ids)].sum(axis=0, dtype=np.float64)
        norms = np.linalg.norm(pooled, axis=1, keepdims=True)
        if not np.isfinite(norms).all() or (norms == 0).any():
            raise ValueError("invalid embedding")
        return (pooled / norms).astype("<f4").tobytes()


class Handler(socketserver.StreamRequestHandler):
    timeout = 10

    def handle(self):
        try:
            data = self.rfile.readline(1 << 20)
            if not data.endswith(b"\n"):
                return
            texts = json.loads(data)
            if not isinstance(texts, list) or not 1 <= len(texts) <= 128:
                return
            if not all(isinstance(t, str) and 0 < len(t.encode()) <= 4096 for t in texts):
                return
            result = self.server.encoder.encode(texts)
            self.wfile.write(MODEL.encode() + b"\n" + result)
        except Exception:
            # Never log either text or model output, even on malformed requests.
            return


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--model-dir", type=Path, required=True)
    parser.add_argument("--socket", type=Path, required=True)
    args = parser.parse_args()
    os.umask(0o077)
    sock = args.socket
    folder = sock.parent.lstat()
    if (
        not sock.is_absolute()
        or not stat.S_ISDIR(folder.st_mode)
        or folder.st_mode & 0o077
        or folder.st_uid != os.getuid()
    ):
        parser.error("use a private, owned 0700 directory and an absolute socket path")
    encoder = Encoder(args.model_dir)
    signal.signal(signal.SIGTERM, lambda *_: exit_worker())
    with socketserver.UnixStreamServer(str(sock), Handler) as server:
        server.encoder = encoder
        try:
            server.serve_forever()
        finally:
            sock.unlink(missing_ok=True)


def exit_worker():
    raise SystemExit(0)


if __name__ == "__main__":
    main()
