# Fixture SSH host for agent-ssh-proxy end-to-end tests.
#
# Test-only image: it bakes throwaway host keys, creates one dedicated test
# account and generates a fresh client key pair at container start (the private
# half is copied out for the API to import). It never touches user SSH keys.
#
# Build:  docker build -t agent-ssh-proxy-test-ssh tests/ssh
# Run:    see tests/ssh/README.md
FROM alpine:3.20

RUN apk add --no-cache openssh bash \
 && adduser -D -h /home/agenttest -s /bin/bash agenttest \
 && mkdir -p /fixture /run/sshd \
 && ssh-keygen -A

COPY sshd_config /etc/ssh/sshd_config
COPY entrypoint.sh /usr/local/bin/fixture-entrypoint.sh
RUN chmod 0755 /usr/local/bin/fixture-entrypoint.sh

EXPOSE 22

# SSH_TEST_PASSWORD (fixture-only test password) is required at run time.
ENTRYPOINT ["/usr/local/bin/fixture-entrypoint.sh"]
