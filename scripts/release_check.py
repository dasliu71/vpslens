"""Check the Git index before a public release. No network, no secret output."""
import subprocess
import re
import sys
import hashlib
from pathlib import PurePosixPath

def git(*args):
    return subprocess.check_output(["git", *args])

paths=[p.decode() for p in git('ls-files','-z').split(b'\0') if p]
fail=[]
for p in paths:
    name=PurePosixPath(p).name.lower()
    if re.search(r'(^\.env|\.key|\.db|\.sqlite|\.pem|\.log|\.bak|\.p12|\.tgz|\.tar|\.zip|^config.*\.json$)',name) and name!="config.example.json":
        fail.append(p)
    blob=git('show',':'+p)
    if p=='asn.bin':
        if hashlib.sha256(blob).hexdigest()!='5fea93ada6d5aba3820570df8198bc67c51ea3004eed0dd16dd1aef2b0718023':
            fail.append(p)
        continue
    if p in ['docs/'+lang+suffix+'.png' for lang in ['en','zh'] for suffix in ['','-dark','-history','-compare','-fleet','-speed','-routes','-traffic']] + [f'docs/v66-{view}-{width}.png' for view in ('fleet','compare','quality') for width in (390,1366)]:
        if not blob.startswith(b'\x89PNG') or any(x in blob for x in (b'eXIf',b'tEXt',b'iTXt')):fail.append(p)
        continue
    try: text=blob.decode()
    except UnicodeDecodeError:
        fail.append(p)
        continue
    if re.search(r'(?im)(-----BEGIN [A-Z ]*PRIVATE KEY-----|https://(?:drive|docs)\.google\.com/|"(?:Token|Password)"\s*:\s*"[A-Za-z0-9_+/.=-]{20,}"|(?:gh[pousr]_|github_pat_)[A-Za-z0-9_]{20,}|(?:/Users/|/home/|/workspace/)[\w-]+/)',text):
        fail.append(p)
if fail:sys.exit("Inspect staged files: "+', '.join(sorted(set(fail))))
print("Public index check passed:",len(paths),"files")
