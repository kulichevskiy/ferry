"""Verify an offline Ferry archive against a previously trusted signer."""
import argparse
import hashlib
import io
import os
from pathlib import Path
import subprocess
import tempfile
from zipfile import ZipFile


def install(archive, signers, directory):
    manifest = archive.parent / 'SHA256SUMS'
    raw = manifest.read_bytes()
    subprocess.run(['ssh-keygen', '-Y', 'verify', '-n', 'ferry-release', '-I', 'ferry',
                    '-f', signers, '-s', str(manifest) + '.sig'], input=raw, check=True)
    data = archive.read_bytes()
    expected = hashlib.sha256(data).hexdigest() + '  ' + archive.name
    if expected not in raw.decode().splitlines():
        raise SystemExit('Archive is not in the signed manifest')
    filename = 'ferry.exe' if os.name == 'nt' else 'ferry'
    with ZipFile(io.BytesIO(data)) as z:
        binary = z.read(filename)
    directory.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=directory, delete=False) as tmp:
        tmp.write(binary)
        tmp.flush()
        os.fsync(tmp.fileno())
    stage = Path(tmp.name)
    try:
        stage.chmod(0o755)
        os.replace(stage, directory / filename)
    finally:
        stage.unlink(missing_ok=True)
    print(directory / filename)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('archive', type=Path)
    parser.add_argument('--signers', required=True, type=Path)
    parser.add_argument('--bin', type=Path, default=Path.home() / '.local' / 'bin')
    args = parser.parse_args()
    install(args.archive, args.signers, args.bin)
