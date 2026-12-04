from __future__ import annotations

import os
import pathlib
import subprocess

import pytest

SCRIPT = pathlib.Path(__file__).resolve().parents[2] / "scripts" / "r2" / "upload-library.sh"

FAKE_ENV = """R2_ENDPOINT=https://abc123def456.r2.cloudflarestorage.com
R2_ACCESS_KEY_ID=DUMMYACCESSKEY1234567890ABCDEFGHIJ
R2_SECRET_ACCESS_KEY=DUMMYSECRETKEY1234567890ABCDEFGHIJ1234567890ABCDEFGHIJKLMNOP
R2_BUCKET=game-jota
"""


def make_fixture(tmp_path: pathlib.Path):
    env_file = tmp_path / "env"
    env_file.write_text(FAKE_ENV)
    os.chmod(env_file, 0o600)
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    fake = bin_dir / "rclone"
    fake.write_text(
        "#!/usr/bin/env bash\n"
        'printf "%s\\n" "$@" >> "$FAKE_RCLONE_LOG"\n'
        'exit "${FAKE_RCLONE_RC:-0}"\n'
    )
    os.chmod(fake, 0o755)
    record = tmp_path / "rclone-args.log"
    return env_file, bin_dir, record


def run_script(env_file, bin_dir, record, *args, extra_env=None):
    env = {k: v for k, v in os.environ.items() if not k.startswith("R2_")}
    env.update(
        {
            "GAME_JOTA_ENV_FILE": str(env_file),
            "PATH": f"{bin_dir}:{env.get('PATH', '')}",
            "FAKE_RCLONE_LOG": str(record),
        }
    )
    if extra_env:
        env.update(extra_env)
    return subprocess.run(
        ["bash", str(SCRIPT), *args],
        capture_output=True,
        text=True,
        env=env,
        timeout=30,
    )


def read_record(record: pathlib.Path) -> list[str]:
    return record.read_text().splitlines() if record.exists() else []


def test_dry_run_valida_e_nao_envia_bytes(tmp_path):
    env_file, bin_dir, record = make_fixture(tmp_path)
    rom = tmp_path / "Jogo Legal.iso"
    rom.write_bytes(b"ISO-FAKE" * 10)

    result = run_script(env_file, bin_dir, record, "--platform", "psp", "--local", str(rom), "--dry-run")

    assert result.returncode == 0, result.stderr
    args = read_record(record)
    assert "copyto" in args
    assert "r2:game-jota/roms/psp/Jogo Legal.iso" in args
    assert "--dry-run" in args
    assert str(rom) in args
    # contrato rclone: flags antes do "--"; source/dest são os 2 últimos.
    assert args[-3] == "--"
    assert args[-2] == str(rom)
    assert args[-1] == "r2:game-jota/roms/psp/Jogo Legal.iso"
    assert "DRY-RUN OK" in result.stdout
    assert "UPLOAD_OK" not in result.stdout
    # credenciais nunca aparecem em stdout/stderr
    assert "DUMMYSECRETKEY" not in result.stdout + result.stderr
    assert "DUMMYACCESSKEY" not in result.stdout + result.stderr


def test_upload_real_monta_destino_e_remove_dry_run(tmp_path):
    env_file, bin_dir, record = make_fixture(tmp_path)
    rom = tmp_path / "Jogo.cso"
    rom.write_bytes(b"CSO")

    result = run_script(env_file, bin_dir, record, "--platform", "psp", "--local", str(rom))

    assert result.returncode == 0, result.stderr
    args = read_record(record)
    assert "r2:game-jota/roms/psp/Jogo.cso" in args
    assert "--dry-run" not in args
    assert "UPLOAD_OK: r2:game-jota/roms/psp/Jogo.cso" in result.stdout


def test_plataforma_invalida_e_extensao_errada_sao_recusadas(tmp_path):
    env_file, bin_dir, record = make_fixture(tmp_path)
    rom = tmp_path / "Jogo.iso"
    rom.write_bytes(b"x")

    bad_platform = run_script(env_file, bin_dir, record, "--platform", "snes", "--local", str(rom))
    assert bad_platform.returncode == 2
    assert "plataforma inválida" in bad_platform.stderr

    exe = tmp_path / "Virus.exe"
    exe.write_bytes(b"MZ")
    bad_ext = run_script(env_file, bin_dir, record, "--platform", "psp", "--local", str(exe))
    assert bad_ext.returncode == 3
    assert "não permitida" in bad_ext.stderr
    assert read_record(record) == []


def test_caminho_proibido_e_symlink_sao_recusados(tmp_path):
    env_file, bin_dir, record = make_fixture(tmp_path)
    secret_dir = tmp_path / ".secrets"
    secret_dir.mkdir()
    secret = secret_dir / "API-R2"
    secret.write_text("segredo")

    forbidden = run_script(env_file, bin_dir, record, "--platform", "psp", "--local", str(secret))
    assert forbidden.returncode == 3
    assert "caminho proibido" in forbidden.stderr

    real = tmp_path / "Real.iso"
    real.write_bytes(b"x")
    link = tmp_path / "Link.iso"
    link.symlink_to(real)
    symlink = run_script(env_file, bin_dir, record, "--platform", "psp", "--local", str(link))
    assert symlink.returncode == 2
    assert "symlink" in symlink.stderr

    hidden = tmp_path / ".oculto.iso"
    hidden.write_bytes(b"x")
    hidden_result = run_script(env_file, bin_dir, record, "--platform", "psp", "--local", str(hidden))
    assert hidden_result.returncode == 3
    assert "ocultos" in hidden_result.stderr
    assert read_record(record) == []


def test_sem_credenciais_falha_antes_do_rclone(tmp_path):
    env_file = tmp_path / "env-vazio"
    env_file.write_text("")
    bin_dir, record = (tmp_path / "bin"), (tmp_path / "log")
    bin_dir.mkdir()
    fake = bin_dir / "rclone"
    fake.write_text("#!/usr/bin/env bash\nexit 0\n")
    os.chmod(fake, 0o755)

    rom = tmp_path / "x.iso"
    rom.write_bytes(b"x")
    result = run_script(env_file, bin_dir, record, "--platform", "ps2", "--local", str(rom))
    assert result.returncode == 4
    assert "R2_ENDPOINT ausente" in result.stderr
    assert not record.exists()


def test_teto_de_tamanho_e_opcao_disfarcada_sao_recusados(tmp_path):
    env_file, bin_dir, record = make_fixture(tmp_path)
    rom = tmp_path / "Grande.iso"
    rom.write_bytes(b"x" * 10)

    too_big = run_script(
        env_file, bin_dir, record, "--platform", "ps2", "--local", str(rom),
        extra_env={"GAME_JOTA_R2_MAX_UPLOAD_GB": "0"},
    )
    assert too_big.returncode == 3
    assert "teto" in too_big.stderr

    dashed = tmp_path / "-Jogo.iso"
    dashed.write_bytes(b"x")
    dashed_result = run_script(env_file, bin_dir, record, "--platform", "ps2", "--local", f"./{dashed.name}")
    # caminho relativo não começa com '-', mas o basename sim → recusado
    assert dashed_result.returncode in (2, 3)


def test_firmware_vai_para_prefixo_firmware(tmp_path):
    env_file, bin_dir, record = make_fixture(tmp_path)
    firmware = tmp_path / "firmware.bin"
    firmware.write_bytes(b"FW")

    result = run_script(
        env_file, bin_dir, record, "--platform", "firmware", "--local", str(firmware), "--dry-run"
    )

    assert result.returncode == 0, result.stderr
    args = read_record(record)
    assert "r2:game-jota/firmware/firmware.bin" in args


def test_falha_do_rclone_retorna_erro_sem_segredo(tmp_path):
    env_file, bin_dir, record = make_fixture(tmp_path)
    rom = tmp_path / "Jogo.iso"
    rom.write_bytes(b"x")

    result = run_script(
        env_file, bin_dir, record, "--platform", "ps3", "--local", str(rom),
        extra_env={"FAKE_RCLONE_RC": "6"},
    )

    assert result.returncode == 6
    assert "falha no rclone" in result.stderr
    assert "DUMMYSECRETKEY" not in result.stdout + result.stderr
    assert "DUMMYACCESSKEY" not in result.stdout + result.stderr
