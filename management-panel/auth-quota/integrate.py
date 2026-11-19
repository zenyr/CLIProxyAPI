"""Install passive auth-card quota support into the pinned panel source."""
from pathlib import Path
import hashlib
import shutil
import sys

root = Path(sys.argv[1]) / 'src/features/authFiles'
target = root / 'components/AuthFileQuotaSection.tsx'
expected = 'f6406f1a513660345f3fcd3ad92d9a8ef7ab7b8ca6eb9ec6153397ae88d40023'
source = Path(__file__).parent
if target.read_bytes() != (source/'AuthFileQuotaSection.tsx').read_bytes():
    if hashlib.sha256(target.read_bytes()).hexdigest() != expected:
        raise SystemExit('AuthFileQuotaSection differs from the pinned source')
    shutil.copyfile(source/'AuthFileQuotaSection.tsx', target)
shutil.copyfile(source/'passiveQuota.ts', root/'passiveQuota.ts')
