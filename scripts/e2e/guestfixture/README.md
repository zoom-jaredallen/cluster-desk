# Scheduled two-guest acceptance fixture

Use only in a disposable cluster during one fixed policy window. This example reads the status of a paired application from the primary Kubernetes Service `reader.lab.svc:8080`. It has no Kubernetes credentials and accepts no target URLs. It is specific to the [guest qualification](../../../docs/multus-qualification.md).

## Application contract

1. Start a web guest with two identical HTTP greetings on 8080 and 8081. Each returns `web <secondary IPv4>`. Publish 8080 through a primary Service. Start a reader guest with a primary Service on 8080. Both guests use primary masquerade and the same isolated secondary bridge.
2. Have the reader refresh its status page atomically every few seconds, using the primary web Service, secondary greeting on 8080, and secondary control on 8081. A healthy example is shown below. The timestamp is the guest sample time in Unix seconds. Synchronize clocks.

   ```text
   1796370904 reader=10.246.77.8 primary=web 10.246.77.6 secondary=web 10.246.77.6 control=web 10.246.77.6
   ```

3. Establish that all three greetings work. Keep both listeners healthy throughout. Restrict only the secondary 8080 greeting in one direction. For the CirrOS reader the expected secondary result during restriction is the literal `wget: download timed out`. An unexpected greeting produces a failed report. Unknown errors, a missing control, wrong addresses or samples older than 30 seconds fail the runner without a verdict. A timeout alone is ambiguous. Confirm service health independently and restore both greetings after each test.
4. Pin the receiving web interface for ingress or sending reader interface for egress. Put its current API observation, the two actual secondary addresses and the start time **after** convergence into a ConfigMap key named `pin.json` in the release namespace.

   ```json
   {"observation":"<64 lowercase hex characters>","reader":"10.246.77.8","web":"10.246.77.6","since":1796370890}
   ```

   The pin represents a single unchanged test window. The runner carries that fixed identity on both sides of the sample. The API checks the live identity again on read. Install the schedule suspended first. Its own NetworkPolicy can change the observation. Suspend and repin for each new window, including guest restarts. Never reuse a window across policy changes. This fixture only measures the specified direction.

## Build and run

From the repository root, build for the isolated node's architecture. Use a temporary build context.

```sh
out=$(mktemp -d)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$out/guestfixture" ./scripts/e2e/guestfixture
docker build --platform linux/amd64 -f scripts/e2e/guestfixture/Dockerfile -t guestfixture:local "$out"
```

Import the image into the disposable runtime or publish it to your test registry. Set Helm values `verification.enabled=true`, `verification.intervalMinutes=1`, `verification.runnerImage=<repository>@sha256:<digest>` and `verification.runnerConfigMap=<pin ConfigMap>`. Inspect the Job, its two containers and **Security groups → Interfaces**. A failed expectation should produce both a failed Job and a failed interface result. Remove the test installation with the disposable cluster. Do not deploy this fixture to a shared LAN.
