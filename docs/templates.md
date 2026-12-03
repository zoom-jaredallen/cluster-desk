# Reuse VM settings

A VM template saves the guest architecture, virtual CPU count, memory and boot method under a name you choose. Saving, importing and applying templates make no changes to the cluster. Creating a VM still requires the usual permissions and checks.

## Save and apply a template

1. Open **Virtual machines → Create VM**. Choose the boot method, guest architecture, virtual CPUs and memory. You can save these settings before selecting media.
2. Expand **VM templates**, enter a descriptive name such as `Small ARM guest`, and select **Save template**.
3. To reuse the settings, choose a **Saved template**, review its values and select **Apply**. You can edit the values before creating the VM.
4. Check the VM name and namespace. Applying keeps their current form values. It resets node placement to automatic and clears media, installer confirmation, guest hostname and SSH key.
5. Select the actual disk or ISO in the current namespace. For an installation, select a separate target and confirm that the installer can overwrite it. Review placement and first-boot settings as needed, then select **Create VM**. See [Managing a VM](vm-management.md) for installation steps.

## Share or remove a template

Templates live in browser storage for this site. Other people using the same browser profile can see them, including after sign-out. Keep sensitive information out of the template name. Clearing site data removes saved templates.

- To share or back up a template, select it and choose **Export JSON**. Each file contains one template.
- To add a shared file, use **Import template (JSON)**. Review it before selecting **Apply**. An existing name, ignoring case, prevents import. Change the name in the file or export and delete the existing copy first.
- To remove a saved template, select **Delete → Confirm delete**. Existing VMs and exported files are unaffected.

## JSON format

Version 1 accepts these six fields. The file must be at most 16 KiB.

```json
{
  "version": 1,
  "name": "Small ARM guest",
  "architecture": "arm64",
  "cpu": 2,
  "memoryGiB": 4,
  "bootMethod": "boot"
}
```

Use a name of 1–64 characters. Choose `arm64` or `amd64`, 1–128 whole virtual CPUs and 1–1024 whole GiB of memory. Use `boot` for an existing disk or live ISO and `install` for an ISO installation. Imports reject extra fields.
