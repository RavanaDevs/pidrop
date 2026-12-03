# Security policy

PiDrop moves files between people's devices, so security reports are taken
seriously. Thank you for helping.

## Reporting a vulnerability

Please **do not open a public issue** for a vulnerability.

Report it privately through GitHub: open the repository's **Security** tab
and choose **Report a vulnerability**. Include what you found, how to
reproduce it, and the version or commit you tested.

You can expect an acknowledgement within 7 days. PiDrop is maintained in
spare time, so a fix may take longer; you will be kept informed, and credited
in the release notes unless you prefer otherwise.

## Supported versions

PiDrop is before 1.0. Only the latest release gets security fixes. Upgrade to
it before reporting, if you can.

## Scope

PiDrop is designed to be reachable only from your home network. Reports are
especially welcome about:

- reaching a PiDrop server from outside the LAN with the documented setup;
- a guest, or an unpaired device, seeing devices or files it should not;
- device tokens, pairing codes or invite links being guessable or reusable;
- a file name or upload that writes outside PiDrop's data directory;
- a download that runs as active content in the browser.
