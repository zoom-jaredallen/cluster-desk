#!/bin/sh
# Run in a new private fixture directory on the dedicated node.
set -eu
umask 077
test ! -e ca.key && test ! -e fixture.key || exit 1
openssl req -x509 -newkey rsa:2048 -nodes -keyout ca.key -out ca.pem -days 2 -subj /CN=fixture-root -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign'
openssl req -new -newkey rsa:2048 -nodes -keyout fixture.key -out req -subj /CN=console.desk.test
printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'keyUsage=critical,digitalSignature,keyEncipherment' 'extendedKeyUsage=serverAuth' 'subjectAltName=DNS:console.desk.test,DNS:api.ui.com,DNS:api.cloudflare.com,DNS:route53.amazonaws.com,DNS:route53.us-east-1.amazonaws.com' >ext
openssl x509 -req -in req -CA ca.pem -CAkey ca.key -CAcreateserial -days 1 -extfile ext -out leaf.pem
