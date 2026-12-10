#!/usr/bin/env python3
"""Extract a ZIP atomically, refusing traversal, links and insufficient space."""
import os
from pathlib import Path
import shutil
import stat
import sys
import tempfile
import zipfile

archive, destination = map(Path, sys.argv[1:])
if destination.exists():
    sys.exit(0)
with zipfile.ZipFile(archive) as z:
    for entry in z.infolist():
        name = entry.filename.replace('\\', '/')
        if name.startswith('/') or '..' in Path(name).parts or ':' in name or stat.S_ISLNK(entry.external_attr >> 16):
            raise ValueError('Unsafe ZIP member')
    if sum(e.file_size for e in z.infolist()) + 2 * 1024**3 > shutil.disk_usage(destination.parent).free:
        raise ValueError('Not enough space for extracted game and shaders')
    stage = Path(tempfile.mkdtemp(prefix='.extract-', dir=destination.parent))
    try:
        z.extractall(stage)
        os.rename(stage, destination)
    finally:
        if stage.exists():
            shutil.rmtree(stage)
