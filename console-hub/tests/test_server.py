from __future__ import annotations

import importlib.util
import tempfile
import unittest
from pathlib import Path


SPEC = importlib.util.spec_from_file_location(
    "game_jota_hub", Path(__file__).resolve().parents[1] / "server.py"
)
assert SPEC and SPEC.loader
hub = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(hub)


class LibraryTests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        hub.LIBRARY_ROOT = self.root
        for system in hub.SYSTEMS:
            (self.root / "roms" / system).mkdir(parents=True)

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_lists_only_supported_games(self) -> None:
        (self.root / "roms/psp/Ben_10.cso").touch()
        (self.root / "roms/ps2/Corrida.iso").touch()
        (self.root / "roms/ps3/segredo.txt").touch()
        games = hub.library_items()
        self.assertEqual([game["id"] for game in games], ["psp:Ben_10.cso", "ps2:Corrida.iso"])
        self.assertEqual(games[0]["name"], "Ben 10")

    def test_builds_emulator_command_inside_library(self) -> None:
        game = self.root / "roms/psp/Jogo.cso"
        game.touch()
        command = hub.safe_game_command("psp:Jogo.cso")
        self.assertEqual(command[-1], str(game))
        self.assertEqual(command[0], "ppsspp")

    def test_rejects_path_traversal(self) -> None:
        outside = self.root / "fora.iso"
        outside.touch()
        with self.assertRaises(ValueError):
            hub.safe_game_command("ps2:../../fora.iso")


if __name__ == "__main__":
    unittest.main()
