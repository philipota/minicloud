#!/usr/bin/env python3
"""Installateur de release avec auto-update depuis GitHub Releases.

S'appuie sur des mécanismes standards : GitHub Releases + archive tar.gz +
SHA256SUMS, répertoires de releases versionnés et lien symbolique `current`.
Pas de gestionnaire maison de snapshots ni de base d'état.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.error
import urllib.request
from pathlib import Path

DEFAULT_INSTALL_ROOT = "/opt/arp-homelab"
DEFAULT_ENV_FILE = "~/.config/arp-homelab/install.env"
USER_AGENT = "arp-homelab-installer"


def parse_repo_slug(value: str) -> str:
    value = value.strip()
    if not value or value.startswith("CHANGE_ME"):
        raise ValueError("HOMELAB_GITHUB_REPO non configuré (format owner/repo)")
    if value.startswith("git@") or "://" in value:
        value = repo_slug_from_remote(value)
    parts = value.strip("/").split("/")
    if len(parts) != 2 or not all(parts):
        raise ValueError(f"repo GitHub invalide: {value!r} (format owner/repo)")
    return f"{parts[0]}/{parts[1]}"


def repo_slug_from_remote(url: str) -> str:
    url = url.strip()
    if url.startswith("git@") and ":" in url:
        path = url.split(":", 1)[1]
    elif "://" in url:
        path = url.split("://", 1)[1].split("/", 1)[1]
    else:
        path = url
    if path.endswith(".git"):
        path = path[:-4]
    parts = path.strip("/").split("/")
    if len(parts) < 2:
        raise ValueError(f"remote GitHub invalide: {url!r}")
    return f"{parts[-2]}/{parts[-1]}"


def read_env_value(path: Path, key: str) -> str | None:
    if not path.exists():
        return None
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        if k.strip() == key:
            return v.strip().strip("'\"")
    return None


def resolve_repo_slug(args: argparse.Namespace, env_file: Path, here: Path) -> str:
    candidates = [
        args.github_repo,
        os.environ.get("HOMELAB_GITHUB_REPO"),
        read_env_value(env_file, "HOMELAB_GITHUB_REPO"),
    ]
    for c in candidates:
        if c and not c.startswith("CHANGE_ME"):
            return parse_repo_slug(c)
    # fallback : remote git du dépôt local si présent
    try:
        out = subprocess.run(
            ["git", "-C", str(here), "remote", "get-url", "origin"],
            capture_output=True, text=True, check=False,
        )
        if out.returncode == 0 and out.stdout.strip():
            return repo_slug_from_remote(out.stdout.strip())
    except Exception:
        pass
    raise ValueError(
        "dépôt GitHub inconnu : définir HOMELAB_GITHUB_REPO=owner/repo dans "
        f"{env_file} ou passer --github-repo owner/repo"
    )


def github_api_json(url: str, token: str | None = None) -> dict:
    req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT, "Accept": "application/vnd.github+json"})
    if token:
        req.add_header("Authorization", f"Bearer {token}")
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))


def api_base_url() -> str:
    return os.environ.get("HOMELAB_GITHUB_API_URL", "https://api.github.com").rstrip("/")


def get_release(slug: str, tag: str | None = None, token: str | None = None) -> dict:
    base = api_base_url()
    if tag:
        candidates = [tag] if tag.startswith("v") else [f"v{tag}", tag]
        last_exc: Exception | None = None
        for t in candidates:
            try:
                return github_api_json(f"{base}/repos/{slug}/releases/tags/{t}", token)
            except Exception as exc:  # noqa: BLE001
                last_exc = exc
        raise RuntimeError(f"release introuvable pour {tag}: {last_exc}")
    return github_api_json(f"{base}/repos/{slug}/releases/latest", token)


def select_asset(release: dict, predicate) -> dict:
    for asset in release.get("assets", []):
        if predicate(asset.get("name", "")):
            return asset
    raise RuntimeError(f"asset introuvable dans la release {release.get('tag_name')}")


def download_file(url: str, dest: Path, token: str | None = None) -> None:
    req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
    if token:
        req.add_header("Authorization", f"Bearer {token}")
    dest.parent.mkdir(parents=True, exist_ok=True)
    with urllib.request.urlopen(req, timeout=120) as resp, dest.open("wb") as f:
        shutil.copyfileobj(resp, f)


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def checksum_for(checksums_text: str, filename: str) -> str:
    for line in checksums_text.splitlines():
        parts = line.strip().split()
        if len(parts) == 2 and parts[1].lstrip("*") == filename:
            return parts[0].lower()
    raise ValueError(f"checksum absent pour {filename}")


def verify_sha256(path: Path, expected: str) -> None:
    actual = sha256_file(path)
    if actual.lower() != expected.lower():
        raise ValueError(f"checksum invalide pour {path.name}: {actual} != {expected}")


def safe_extract(archive: Path, dest: Path) -> Path:
    dest.mkdir(parents=True, exist_ok=True)
    with tarfile.open(archive, "r:gz") as tf:
        for member in tf.getmembers():
            target = (dest / member.name).resolve()
            if not str(target).startswith(str(dest.resolve())):
                raise ValueError(f"chemin d'archive interdit: {member.name}")
        tf.extractall(dest)
    dirs = [p for p in dest.iterdir() if p.is_dir()]
    if len(dirs) == 1 and (dirs[0] / "install.sh").exists():
        return dirs[0]
    if (dest / "install.sh").exists():
        return dest
    raise ValueError("archive de release invalide (install.sh absent)")


def _run(cmd: list[str], use_sudo: bool, check: bool = True) -> subprocess.CompletedProcess:
    full = ["sudo", *cmd] if use_sudo and os.geteuid() != 0 else cmd
    return subprocess.run(full, check=check)


def install_release_archive(
    archive: Path,
    tag: str,
    install_root: Path,
    use_sudo: bool = True,
) -> Path:
    releases_dir = install_root / "releases"
    target = releases_dir / tag
    with tempfile.TemporaryDirectory() as tmp:
        extracted = safe_extract(archive, Path(tmp))
        if use_sudo and os.geteuid() != 0:
            _run(["install", "-d", "-m", "0755", str(releases_dir)], use_sudo=True)
            if target.exists():
                _run(["rm", "-rf", str(target)], use_sudo=True)
            _run(["cp", "-a", str(extracted), str(target)], use_sudo=True)
        else:
            releases_dir.mkdir(parents=True, exist_ok=True)
            if target.exists():
                shutil.rmtree(target)
            shutil.copytree(extracted, target)
    current = install_root / "current"
    link_tmp = install_root / "current.next"
    if use_sudo and os.geteuid() != 0:
        _run(["ln", "-sfn", str(target), str(link_tmp)], use_sudo=True)
        _run(["mv", "-Tf", str(link_tmp), str(current)], use_sudo=True)
    else:
        if link_tmp.exists() or link_tmp.is_symlink():
            link_tmp.unlink()
        link_tmp.symlink_to(target)
        os.replace(link_tmp, current)
    return target


def list_releases(install_root: Path) -> list[str]:
    rdir = install_root / "releases"
    if not rdir.exists():
        return []
    return sorted(p.name for p in rdir.iterdir() if p.is_dir())


def current_release(install_root: Path) -> str | None:
    cur = install_root / "current"
    if not cur.exists():
        return None
    return cur.resolve().name


def run_stack_install(repo_dir: Path, env_file: Path, dry_run: bool = False, skip_host: bool = False) -> int:
    script = repo_dir / "install.sh"
    if not script.exists():
        raise FileNotFoundError(script)
    cmd = [str(script), "--env-file", str(env_file)]
    if dry_run:
        cmd.append("--dry-run")
    if skip_host:
        cmd.append("--skip-host")
    res = subprocess.run(cmd)
    return res.returncode


def install_latest(
    slug: str,
    tag: str | None,
    install_root: Path,
    env_file: Path,
    token: str | None,
    use_sudo: bool = True,
    force: bool = False,
) -> Path:
    release = get_release(slug, tag, token)
    release_tag = release["tag_name"]
    version = release_tag.lstrip("v")
    archive_asset = select_asset(release, lambda n: n.endswith(f"-{version}.tar.gz") or n.endswith(".tar.gz"))
    checksums_asset = select_asset(release, lambda n: n == "SHA256SUMS" or n.endswith("SHA256SUMS"))
    current = current_release(install_root)
    target = install_root / "releases" / release_tag
    if current == release_tag and target.exists() and not force:
        print(f"installateur déjà à jour: {release_tag}")
        return target
    with tempfile.TemporaryDirectory() as tmp:
        tmpdir = Path(tmp)
        archive_path = tmpdir / archive_asset["name"]
        sums_path = tmpdir / "SHA256SUMS"
        download_file(archive_asset["browser_download_url"], archive_path, token)
        download_file(checksums_asset["browser_download_url"], sums_path, token)
        expected = checksum_for(sums_path.read_text(encoding="utf-8"), archive_asset["name"])
        verify_sha256(archive_path, expected)
        print(f"installation release {release_tag} -> {target}")
        return install_release_archive(archive_path, release_tag, install_root, use_sudo=use_sudo)


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--here", default=None, help="répertoire du script install-release.sh")
    ap.add_argument("--github-repo", default=None)
    ap.add_argument("--version", default=None, help="tag de release à installer (par défaut dernière)")
    ap.add_argument("--rollback", action="store_true", help="revenir à la release locale précédente")
    ap.add_argument("--no-self-update", action="store_true", help="utiliser le dépôt local sans télécharger")
    ap.add_argument("--force", action="store_true", help="réinstaller même si déjà à jour")
    ap.add_argument("--install-root", default=DEFAULT_INSTALL_ROOT)
    ap.add_argument("--env-file", default=DEFAULT_ENV_FILE)
    ap.add_argument("--no-sudo", action="store_true", help="pour tests locaux uniquement")
    ap.add_argument("--skip-stack-install", action="store_true", help="gérer seulement l'installateur (CI/tests)")
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--skip-host", action="store_true")
    return ap.parse_args()


def main() -> int:
    args = parse_args()
    here = Path(args.here or Path(__file__).resolve().parent.parent).resolve()
    env_file = Path(os.path.expanduser(args.env_file))
    install_root = Path(args.install_root)
    use_sudo = not args.no_sudo and os.geteuid() != 0
    auth = os.environ.get("GITHUB_TOKEN") or os.environ.get("GH_TOKEN")

    if args.rollback:
        releases = list_releases(install_root)
        if not releases:
            print("Aucune release locale dans " + str(install_root / "releases"), file=sys.stderr)
            return 1
        current = current_release(install_root)
        if args.version:
            target_tag = args.version if args.version in releases else f"v{args.version}"
            if target_tag not in releases:
                print(f"Release locale introuvable: {target_tag}", file=sys.stderr)
                return 1
        else:
            if current in releases and releases.index(current) > 0:
                target_tag = releases[releases.index(current) - 1]
            else:
                print("Aucune release précédente à restaurer.", file=sys.stderr)
                return 1
        target = install_root / "releases" / target_tag
        if args.dry_run:
            print(f"[dry-run] rollback installer -> {target_tag}")
            return 0
        if use_sudo:
            link_tmp = install_root / "current.next"
            _run(["ln", "-sfn", str(target), str(link_tmp)], use_sudo=True)
            _run(["mv", "-Tf", str(link_tmp), str(install_root / "current")], use_sudo=True)
        else:
            link_tmp = install_root / "current.next"
            if link_tmp.exists() or link_tmp.is_symlink():
                link_tmp.unlink()
            link_tmp.symlink_to(target)
            os.replace(link_tmp, install_root / "current")
        print(f"installateur rollback -> {target_tag}")
        if args.skip_stack_install:
            return 0
        return run_stack_install(target, env_file, dry_run=args.dry_run, skip_host=args.skip_host)

    if args.no_self_update:
        # Utilise le dépôt local (git pull + ./install.sh) sans passer par GitHub Releases.
        print(f"mode dépôt local: {here}")
        return run_stack_install(here, env_file, dry_run=args.dry_run, skip_host=args.skip_host)

    slug = resolve_repo_slug(args, env_file, here)
    if args.dry_run:
        print(f"[dry-run] repo GitHub: {slug}")
        print(f"[dry-run] vérifier/installer la dernière release dans {install_root} puis lancer install.sh")
        return 0

    target = install_latest(
        slug, args.version, install_root, env_file, auth, use_sudo=use_sudo, force=args.force,
    )
    # Crée le fichier d'environnement persistant s'il n'existe pas encore.
    if not env_file.exists():
        env_file.parent.mkdir(parents=True, exist_ok=True)
        example = target / ".env.example"
        if example.exists():
            shutil.copy2(example, env_file)
            os.chmod(env_file, 0o640)
            print(f"fichier d'environnement créé: {env_file} (à personnaliser)")
    if args.skip_stack_install:
        return 0
    return run_stack_install(target, env_file, dry_run=args.dry_run, skip_host=args.skip_host)


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Exception as exc:
        print(f"ERREUR installateur: {exc}", file=sys.stderr)
        raise SystemExit(1)
