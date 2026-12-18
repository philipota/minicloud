import subprocess
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestHostConfig(unittest.TestCase):
    def test_sysctl_sets_unprivileged_port_start_53(self):
        text = (REPO / "host/sysctl/99-arp-homelab.conf").read_text()
        self.assertIn("net.ipv4.ip_unprivileged_port_start=53", text)

    def test_firewalld_opens_only_allowed_services(self):
        text = (REPO / "host/firewalld/arp-homelab.sh").read_text()
        for svc in ("http", "https"):
            self.assertIn(f"--add-service={svc}", text)
        self.assertIn("service name=dns accept", text)
        self.assertIn("service name=cockpit accept", text)
        self.assertIn("source address=${LAN_CIDR}", text)
        self.assertIn("${VPN_PORT}/udp", text)
        for forbidden in ("5432", "1883", "3000", "9090"):
            self.assertNotIn(forbidden, text)

    def test_ssh_config_requires_pq_kex_and_hybrid_mldsa_signatures(self):
        text = (REPO / "host/ssh/99-arp-homelab-pq.conf").read_text()
        lines = [l.strip() for l in text.splitlines() if l.strip() and not l.strip().startswith("#")]
        self.assertIn("KexAlgorithms mlkem768x25519-sha256", lines)
        self.assertIn("HostKeyAlgorithms ssh-mldsa44-ed25519", lines)
        self.assertIn("PubkeyAcceptedAlgorithms ssh-mldsa44-ed25519", lines)
        self.assertIn("CASignatureAlgorithms ssh-mldsa44-ed25519", lines)

    def test_bootstrap_host_dry_run_does_not_modify_host(self):
        res = subprocess.run(
            ["python3", str(REPO / "scripts/bootstrap_host.py"), "--dry-run"],
            capture_output=True, text=True,
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertIn("[dry-run] host:", res.stdout)

    def test_bootstrap_host_has_no_legacy_cron_touch(self):
        text = (REPO / "scripts/bootstrap_host.py").read_text().lower()
        for bad in ("crontab", "portainer", "~/src"):
            self.assertNotIn(bad, text)

    def test_bootstrap_never_reads_home_ssh_dir(self):
        text = (REPO / "scripts/bootstrap_host.py").read_text()
        self.assertNotIn("~/.ssh", text)
        self.assertNotIn("$HOME/.ssh", text)


if __name__ == "__main__":
    unittest.main()
