#!/usr/bin/env python3
"""Check or refresh vendored audio sources. Ordinary builds never fetch them."""
import argparse
import hashlib
from pathlib import Path
import re
import subprocess
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
LOCK = HERE / 'components.lock'
SUMS = HERE / 'audio.sha256'
REPOS = {'dsp': 'echo-dsp', 'ene': 'echo-neural-engine-rs'}


def pins():
    revisions = {}
    for row in LOCK.read_text().splitlines():
        folder, repo, sha = row.split()
        if (folder in revisions or REPOS.get(folder) != repo or
                not re.fullmatch('[0-9a-f]{40}', sha)):
            raise SystemExit(f'invalid component pin: {row}')
        revisions[folder] = sha
    if revisions.keys() != REPOS.keys():
        raise SystemExit('incomplete component lock')
    return revisions


def snapshot(work, folder, sha):
    repo = work / (folder + '.git')
    dest = work / folder
    url = f'https://github.com/weddle/{REPOS[folder]}.git'
    subprocess.run(['git', 'init', '-q', '--bare', repo], check=True)
    subprocess.run(['git', '-C', repo, 'fetch', '-q', '--no-tags', '--depth=1', url, sha], check=True)
    entries = subprocess.check_output(['git', '-C', repo, 'ls-tree', '-rz', sha])
    dest.mkdir()
    for entry in entries.rstrip(b'\0').split(b'\0'):
        meta, name = entry.decode().split('\t', 1)
        mode, kind, oid = meta.split()
        if (kind != 'blob' or mode not in ('100644', '100755') or
                not re.fullmatch(r'[a-zA-Z0-9._/-]+', name) or name.startswith('/') or
                any(p.lower() in ('', '.', '..', '.git') for p in name.split('/'))):
            raise SystemExit(f'unexpected component entry: {name!r}')
        path = dest / name
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open('xb') as out:
            subprocess.run(['git', '-C', repo, 'cat-file', 'blob', oid], stdout=out, check=True)
        path.chmod(int(mode, 8) & 0o777)


def checksums(work):
    paths = [LOCK, HERE / 'Cargo.toml', HERE / 'native/lib.rs']
    paths.extend(p for folder in REPOS for p in (work / folder).rglob('*') if p.is_file())
    hashes = {}
    for p in paths:
        name = p.relative_to(work if p.is_relative_to(work) else HERE).as_posix()
        with p.open('rb') as f:
            hashes[name] = hashlib.file_digest(f, 'sha256').hexdigest()
    return ''.join(f'{hashes[name]}  {name}\n' for name in sorted(hashes))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--refresh', action='store_true', help='replace clean snapshots from components.lock')
    args = parser.parse_args()
    revisions = pins()
    if args.refresh and subprocess.check_output([
            'git', '-C', HERE, 'status', '--porcelain', '--ignored', '--', *REPOS, SUMS.name]):
        raise SystemExit('refusing to replace edited or untracked files in audio snapshots')
    with TemporaryDirectory(dir=HERE if args.refresh else None) as tmp:
        work = Path(tmp)
        for folder, rev in revisions.items():
            snapshot(work, folder, rev)
        expected = checksums(work)
        if args.refresh:
            for folder in revisions:
                (HERE / folder).rename(work / ('old-' + folder))
                (work / folder).rename(HERE / folder)
            SUMS.write_text(expected)
        else:
            if SUMS.read_text() != expected:
                raise SystemExit('audio.sha256 does not match the pinned sources')
            for folder in revisions:
                subprocess.run(['diff', '-qr', work / folder, HERE / folder], check=True)
    for folder, rev in revisions.items():
        print(f'{REPOS[folder]}: {rev}')


if __name__ == '__main__':
    main()
