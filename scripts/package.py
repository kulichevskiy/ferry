"""Create local release archives. Nothing is published."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import subprocess
import tempfile
from zipfile import ZipFile, ZIP_DEFLATED

ROOT = Path(__file__).resolve().parents[1]
PUBLIC_DOCS = ('LICENSE', 'README.md', 'README.ru.md',
               'docs/guide.md', 'docs/guide.ru.md', 'docs/agent-setup.md', 'docs/ssh-lab.ru.md',
               'CONTRIBUTING.md', 'SECURITY.md', 'AGENTS.md')
TARGETS = ("darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64", "windows-amd64")


def command(*args, **kwargs):
    return subprocess.run(args, cwd=ROOT, check=True, **kwargs)


def notices(env):
    template = '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}'
    modules = command('go', 'list', '-deps', '-f', template, '.', env=env,
                      stdout=subprocess.PIPE, text=True).stdout.splitlines()
    parts = []
    for line in sorted(set(modules)):
        if not line:
            continue
        name, directory = line.split(' ', 1)
        for candidate in sorted(Path(directory).glob('LICENSE*')):
            if candidate.is_file():
                parts.append(name + '\n' + candidate.read_text(errors='replace'))
    return '\n'.join(parts)


def build(version, key, agent=False):
    out = ROOT / 'dist' / version
    out.mkdir(parents=True, exist_ok=False)
    prefix = 'ferry-' + version + '-'
    with tempfile.TemporaryDirectory() as work:
        if agent:
            public = (ROOT / 'scripts/apt/allowed_signers').read_bytes().split(b' ', 1)[1]
            key = str(Path(work) / 'release.pub')
            Path(key).write_bytes(public)
        elif not key:
            key = str(Path(work) / 'local-test-key')
            command('ssh-keygen', '-q', '-t', 'ed25519', '-N', '', '-C', 'ferry-local-test', '-f', key)
            print('Ephemeral test key only. Do not publish as an official release.')
        if not agent:
            public = command('ssh-keygen', '-y', '-f', key, stdout=subprocess.PIPE).stdout
        (out / 'allowed_signers').write_bytes(b'ferry ' + public)
        for target in TARGETS:
            system, arch = target.split('-')
            binary = Path(work) / ('ferry.exe' if system == 'windows' else 'ferry')
            env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED='0')
            command('go', 'build', '-trimpath', '-buildvcs=false', '-ldflags',
                    '-s -w -X main.version=' + version, '-o', binary, '.', env=env)
            with ZipFile(out / (prefix + target + '.zip'), 'w', ZIP_DEFLATED) as archive:
                archive.write(binary, binary.name)
                for name in PUBLIC_DOCS:
                    archive.write(ROOT / name, name)
                archive.writestr('THIRD_PARTY.txt', notices(env))
        with ZipFile(out / (prefix + 'source.zip'), 'w', ZIP_DEFLATED) as archive:
            for pattern in (*PUBLIC_DOCS, '*.go', 'go.mod', 'go.sum',
                            'scripts/package.py', 'scripts/install.py', 'scripts/install.sh',
                            'scripts/apt/*.sh', 'scripts/apt/allowed_signers'):
                for file in sorted(ROOT.glob(pattern)):
                    archive.write(file, file.relative_to(ROOT))
        checks = out / 'SHA256SUMS'
        installer = out / 'install.sh'
        installer.write_bytes((ROOT / 'scripts/install.sh').read_bytes())
        artifacts = sorted([*out.glob('*.zip'), installer])
        checks.write_text(''.join(hashlib.sha256(f.read_bytes()).hexdigest() + '  ' + f.name + '\n'
                                  for f in artifacts))
        command('ssh-keygen', '-Y', 'sign', '-n', 'ferry-release', '-f', key, checks)
        command('ssh-keygen', '-Y', 'verify', '-I', 'ferry', '-n', 'ferry-release',
                '-f', out / 'allowed_signers', '-s', str(checks) + '.sig', input=checks.read_bytes())
    print(out)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('version')
    signer = parser.add_mutually_exclusive_group(required=True)
    signer.add_argument('--key', help='path to an OpenSSH signing key')
    signer.add_argument('--agent', action='store_true', help='sign via ssh-agent with the pinned public key')
    signer.add_argument('--test-key', action='store_true', help='disposable local validation only')
    args = parser.parse_args()
    if not re.fullmatch(r'[a-zA-Z0-9][a-zA-Z0-9._-]*', args.version):
        parser.error('Invalid version')
    build(args.version, args.key, args.agent)
