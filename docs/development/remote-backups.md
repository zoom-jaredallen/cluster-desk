# Remote application backups

An administrator should be able to lose the application claim, retrieve an encrypted archive from another system and demonstrate that the current release can restore it. Kubernetes resources and disks remain outside the archive.

## Contract and acceptance

One implementation owns the following changes.

1. The storage adapter uses the official AWS Go v2 S3 client for AWS and compatible endpoints. Helm fixes the HTTPS destination, dedicated prefix, optional private trust root and mounted credentials. No additional Kubernetes grants or MCP tools. Disabled installations make no remote requests.
2. A single background worker copies completed encrypted files, reconciles after restart and retries failures independently of local backup creation. It tracks successful writes by destination, object name and ETag. Remote retention may remove only matching uploads after successful recovery verification. Protect the verified copy. Fail closed on listing, integrity and conditional request errors.
3. Verification downloads the newest archive, authenticates it and exercises the application restore transaction in an isolated database. Reopen it, check integrity and compare restored records including the interrupted-task safeguards. Never execute restored work or change the live configuration.
4. Extend the existing administrator-only Settings contract with remote status, revision-checked policy, an immediate verification request and encrypted downloads. Keep local and remote results distinct. Allow a fresh installation to browse the bucket and use the normal reviewed restore. Remote credentials, receipts and deletion authority stay outside portable archives.
5. Exercise failure, retry, isolation, retention boundaries, authorization, chart defaults, browser access on desktop and phone, and a real disposable MinIO endpoint. Keep publication and Kubelab changes separate from local qualification.

See [application storage](../application-storage.md) for deployment, privileges, limits and recovery.
