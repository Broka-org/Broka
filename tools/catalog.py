"""Export the English source strings for a new Broka translation pack."""
from pathlib import Path
import json
import re

base = Path(__file__).resolve().parents[1]
messages = set()
import sys
folders=[('internal','*.go'),('web','*.html')]
if len(sys.argv)>1:
    folders.append((Path(sys.argv[1]).resolve() / 'plugins','*.html'))
for folder,pattern in folders:
    for path in (base / folder).rglob(pattern):
        source = path.read_text()
        for key in re.findall(r'(?:\{\{T\s+[^ ]+\s+|\.(?:T|tr)\(|fail\(\d+,\s*)"[^"]*"[,\s]+"([^"]+)"', source):
            if key not in {'en','fa','ltr','rtl'}:
                messages.add(key)
messages.update(['just now','m ago','h ago','d ago','mo ago','y ago'])
print(json.dumps(dict(Code='xx',Name='Your language',Dir='ltr',Messages={s: '' for s in sorted(messages)}), ensure_ascii=False,indent=2))
