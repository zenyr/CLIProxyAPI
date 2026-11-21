"""Exercise overlay guards using a pinned panel fixture."""
from pathlib import Path
import subprocess
import ast
import sys
import tempfile
import unittest

PANEL = Path(sys.argv.pop(1))
SOURCE = Path(__file__).parent
DATA = Path('src/features/quota/providers/xai/data.ts')
API = Path('src/services/api/apiCall.ts')


class InstallerTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        tree = ast.parse((SOURCE / 'integrate.py').read_text())
        patches = next(ast.literal_eval(node.value) for node in tree.body
                       if isinstance(node, ast.Assign) and any(
                           isinstance(target, ast.Name) and target.id == 'PATCHES'
                           for target in node.targets))
        for relative, _, _, replacements in patches:
            target = self.root / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            text = (PANEL / relative).read_text()
            for old, new in reversed(replacements):
                text = text.replace(new, old, 1)
            target.write_text(text)
        (self.root / 'tests').mkdir()

    def run_installer(self):
        return subprocess.run([sys.executable, str(SOURCE / 'integrate.py'), str(self.root)],
                              capture_output=True, check=False)

    def contents(self):
        return {str(path.relative_to(self.root)): path.read_bytes()
                for path in self.root.rglob('*') if path.is_file()}

    def test_idempotent(self):
        self.assertEqual(self.run_installer().returncode, 0)
        before = self.contents()
        self.assertEqual(self.run_installer().returncode, 0)
        self.assertEqual(self.contents(), before)

    def test_existing_helper_is_preserved(self):
        (self.root / DATA.parent / 'grokUsage.ts').write_text('unrelated implementation')
        before = self.contents()
        self.assertNotEqual(self.run_installer().returncode, 0)
        self.assertEqual(self.contents(), before)

    def test_second_input_mismatch_does_not_change_first(self):
        (self.root / API).write_text('unrelated implementation')
        before = self.contents()
        self.assertNotEqual(self.run_installer().returncode, 0)
        self.assertEqual(self.contents(), before)

    def test_helper_symlink_is_rejected(self):
        outside = self.root / 'outside.ts'
        outside.write_text((SOURCE / 'grokUsage.ts').read_text())
        (self.root / DATA.parent / 'grokUsage.ts').symlink_to(outside)
        before = self.contents()
        self.assertNotEqual(self.run_installer().returncode, 0)
        self.assertEqual(self.contents(), before)


if __name__ == '__main__':
    unittest.main()
