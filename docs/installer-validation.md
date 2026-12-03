# Verify an installation from local ISO media

Use a disposable namespace and an empty target that can be overwritten. The steps below follow the Alpine Linux virtual ISO test. Choose media for the guest architecture and verify the publisher's checksum before uploading. The guest needs access to the Alpine package repository if the ISO lacks bootloader packages.

1. Upload the ISO in **Disks**. Confirm CDI reports success. For a delayed-binding claim, review the intended node and bind the installer there.
2. Create a separate blank filesystem disk. The lab fixture used 4 GiB with one vCPU and 1 GiB of RAM. On local storage, place the VM on the same worker as its media.
3. In **Create VM**, choose ISO installation. Review both volumes and the overwrite warning. Start the guest and open its graphical console.
4. Follow the distribution installer. Configure networking and repositories if necessary. Set a distinctive hostname so the installed environment is recognizable. Confirm the proposed destination is the disposable blank disk before accepting any partition changes.
5. When installation finishes, flush writes and shut down from inside the guest if the run strategy permits it. Otherwise request **Stop** and watch the console and VM events. Record any crash or grace-period expiry. A stopped instance alone does not confirm a clean filesystem shutdown. Wait for the instance and pending actions to clear. A short delay is possible after the inventory first reports **Stopped**.
6. In **Edit VM settings**, put the installed disk first. Save, then detach the installer. Confirm the installed disk remains attached and the ISO remains in **Disks**.
7. Start the VM again. Verify that it reaches the installed system from the target alone and that the console shows the configured hostname. Record any launch retries separately from installation errors.

For repeatable storage and API checks without an interactive installer, use the halted fixture in the [VM management guide](vm-management.md). See [qualification results](validation.md) for the combinations actually exercised. Remove only the disposable test resources and check the reclaim policy for any retained storage.
