from __future__ import annotations

import os
import pathlib
import subprocess

SCRIPT = pathlib.Path(__file__).resolve().parents[2] / "scripts" / "ops" / "issue-trusted-cert.sh"

DOMAIN = "game-jota.example.com"
EMAIL = "ops@example.com"


def make_fake_lego(tmp_path: pathlib.Path) -> tuple[pathlib.Path, pathlib.Path]:
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    log = tmp_path / "lego-args.log"
    fake = bin_dir / "lego"
    fake.write_text(
        "#!/usr/bin/env bash\n"
        'printf "%s\\n" "$@" >> "$FAKE_LEGO_LOG"\n'
        'path=""; domain=""\n'
        'while [[ $# -gt 0 ]]; do\n'
        '  case "$1" in\n'
        '    --path) path="$2"; shift 2 ;;\n'
        '    --domains) domain="$2"; shift 2 ;;\n'
        "    *) shift ;;\n"
        "  esac\n"
        "done\n"
        'mkdir -p "$path/certificates"\n'
        'printf "CERT" > "$path/certificates/$domain.crt"\n'
        'printf "KEY" > "$path/certificates/$domain.key"\n'
    )
    os.chmod(fake, 0o755)
    return fake, log


def run_script(tmp_path, fake_lego=None, *args, extra_env=None):
    env = {k: v for k, v in os.environ.items() if not k.startswith(("GAME_JOTA_", "CF_"))}
    env.update(
        {
            "GAME_JOTA_DOMAIN": DOMAIN,
            "GAME_JOTA_ACME_EMAIL": EMAIL,
            "GAME_JOTA_ACME_PATH": str(tmp_path / "acme"),
            "GAME_JOTA_LEGO_BIN": str(fake_lego or tmp_path / "bin" / "lego"),
            "CF_DNS_API_TOKEN": "token-dummy-nao-vazar-123",
            "FAKE_LEGO_LOG": str(tmp_path / "lego-args.log"),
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


def test_dry_run_nao_chama_lego_e_mostra_plano(tmp_path):
    fake, _log = make_fake_lego(tmp_path)
    result = run_script(tmp_path, fake, "--dry-run")

    assert result.returncode == 0, result.stderr
    assert "DRY-RUN" in result.stdout
    assert DOMAIN in result.stdout
    assert "certificates" in result.stdout
    assert "token-dummy" not in result.stdout + result.stderr
    assert not (tmp_path / "lego-args.log").exists()


def test_emissao_real_chama_lego_dns_cloudflare_e_gera_cert(tmp_path):
    fake, _log = make_fake_lego(tmp_path)
    result = run_script(tmp_path, fake)

    assert result.returncode == 0, result.stderr
    assert "CERT_OK" in result.stdout
    args = (tmp_path / "lego-args.log").read_text().splitlines()
    assert "run" in args
    assert "--accept-tos" in args
    assert "--dns" in args and "cloudflare" in args
    assert "--domains" in args and DOMAIN in args
    assert "--path" in args
    acme = tmp_path / "acme"
    assert (acme / "certificates" / f"{DOMAIN}.crt").read_text() == "CERT"
    assert (acme / "certificates" / f"{DOMAIN}.key").read_text() == "KEY"
    # chave deve ficar restrita e o token nunca aparece em argv/output
    assert oct((acme / "certificates" / f"{DOMAIN}.key").stat().st_mode & 0o777) == "0o600"
    assert "token-dummy-nao-vazar-123" not in result.stdout + result.stderr
    assert not any("token-dummy" in a for a in args)


def test_recusa_dominio_email_e_token_ausentes(tmp_path):
    fake, _log = make_fake_lego(tmp_path)

    sem_dominio = run_script(tmp_path, fake, extra_env={"GAME_JOTA_DOMAIN": ""})
    assert sem_dominio.returncode == 2
    assert "GAME_JOTA_DOMAIN" in sem_dominio.stderr

    dominio_invalido = run_script(tmp_path, fake, extra_env={"GAME_JOTA_DOMAIN": "sem-ponto"})
    assert dominio_invalido.returncode == 2
    assert "FQDN" in dominio_invalido.stderr

    email_invalido = run_script(tmp_path, fake, extra_env={"GAME_JOTA_ACME_EMAIL": "nao-email"})
    assert email_invalido.returncode == 2
    assert "e-mail inválido" in email_invalido.stderr

    sem_token = run_script(tmp_path, fake, extra_env={"CF_DNS_API_TOKEN": ""})
    assert sem_token.returncode == 4
    assert "CF_DNS_API_TOKEN ausente" in sem_token.stderr
    assert not (tmp_path / "lego-args.log").exists()


def test_lego_ausente_falha_antes_de_qualquer_rede(tmp_path):
    result = run_script(tmp_path, tmp_path / "bin" / "lego-nao-existe", "--dry-run")
    assert result.returncode == 3
    assert "lego não encontrado" in result.stderr
