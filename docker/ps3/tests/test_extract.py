import pathlib
import subprocess
import tempfile
import unittest
import zipfile

SCRIPT = pathlib.Path(__file__).resolve().parents[1] / 'extract-game.py'

class ExtractTest(unittest.TestCase):
    def test_valid_and_traversal(self):
        for name, ok in [('GAME/PS3_GAME/PARAM.SFO', True), ('../escape', False), ('/escape', False), ('C:/escape', False)]:
            with self.subTest(name=name), tempfile.TemporaryDirectory() as d:
                root = pathlib.Path(d)
                archive = root / 'game.zip'
                with zipfile.ZipFile(archive, 'w') as z:
                    z.writestr(name, b'test')
                p = subprocess.run(['python3', str(SCRIPT), str(archive), str(root/'current')], capture_output=True)
                self.assertEqual(p.returncode == 0, ok)
                self.assertEqual((root/'current').exists(), ok)
                self.assertFalse((root/'escape').exists())

    def test_symlink_rejected(self):
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d)
            with zipfile.ZipFile(root/'bad.zip', 'w') as z:
                info = zipfile.ZipInfo('link'); info.external_attr = 0o120777 << 16
                z.writestr(info, '../../outside')
            p = subprocess.run(['python3', str(SCRIPT), str(root/'bad.zip'), str(root/'current')], capture_output=True)
            self.assertNotEqual(p.returncode, 0)
            self.assertFalse((root/'current').exists())
