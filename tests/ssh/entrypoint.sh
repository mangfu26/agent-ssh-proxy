#!/bin/sh
# Start the fixture sshd. Test-only container: the password and client key are
# throwaway values that must never be reused outside this fixture.
set -eu

if [ -z "${SSH_TEST_PASSWORD:-}" ]; then
  echo "SSH_TEST_PASSWORD is required (fixture-only account password)." >&2
  exit 1
fi

mkdir -p /run/sshd /fixture
# Host keys are baked at build time; regenerate if the image build skipped them.
ssh-keygen -A >/dev/null 2>&1 || true

# Password for the dedicated fixture account. Test-only credential.
printf 'agenttest:%s\n' "$SSH_TEST_PASSWORD" | chpasswd

fixture_key=/fixture/agent-ssh-proxy-test-key
rm -f "$fixture_key" "$fixture_key.pub"
ssh-keygen -q -t ed25519 -N '' -C agent-ssh-proxy-fixture -f "$fixture_key"

mkdir -p /home/agenttest/.ssh
cp "$fixture_key.pub" /home/agenttest/.ssh/authorized_keys
chown -R agenttest:agenttest /home/agenttest/.ssh
chmod 0700 /home/agenttest/.ssh
chmod 0600 /home/agenttest/.ssh/authorized_keys
chmod 0600 "$fixture_key"
chmod 0644 "$fixture_key.pub"

echo "fixture ready: user=agenttest key=$fixture_key"
exec /usr/sbin/sshd -D -e -f /etc/ssh/sshd_config
