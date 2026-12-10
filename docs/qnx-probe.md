# Run the native IPC timeout probe

## Obtain QNX and boot the guest

1. Sign in or create a myQNX account. Request, accept, and deploy the free non-commercial QNX SDP 8.0 license. [QNX Everywhere access](https://www.qnx.com/getqnx)
2. Download the Linux QNX Software Center installer, verify its published checksum, make it executable, and run it as your normal user. Sign in to Software Center and install **QNX Software Development Platform 8.0** (`com.qnx.qnx800`) and **Quick Start Target Image for QEMU** (`com.qnx.qnx800.quickstart.qemu`). Look under **QNX Software Development Platform → Reference Images**. Clear **Show Only Latest Version** if the QEMU package is hidden. This guide assumes `~/qnx800`. Keep these packages and the license outside the repository. [Software Center downloads](https://www.qnx.com/download/group.html?programid=29178), [Linux installation notes](https://www.qnx.com/developers/articles/inst_6963_1.html), [QNX Everywhere release notes](https://www.qnx.com/developers/docs/qnxeverywhere/rel_notes.html)
3. On the physical Linux host, install QEMU if it is missing. QNX lists Ubuntu 22.04 and 24.04 for this target image. Mint 22.3 uses Ubuntu 24.04 packages, and is the host we are trying first. If the SDK or target tooling cannot run on Mint, use an Ubuntu host for the QNX pieces. On the inspected Mint host, APT lists QEMU 8.2. The QNX guide supports basic graphics without Vulkan on QEMU 8. The following is the dependency list QNX documents for Ubuntu 24.04. [QEMU prerequisites](https://www.qnx.com/developers/docs/qnxeverywhere/com.qnx.doc.target_images/topic/qsti_qemu/about.html), [QEMU version guidance](https://www.qnx.com/developers/docs/qnxeverywhere/com.qnx.doc.target_images/topic/qsti_qemu/getting_started.html)

   ```sh
   sudo apt install qemu-system qemu-utils qemu-user qemu-user-binfmt qemu-block-extra libvirt-daemon-system libvirt-clients libguestfs-tools bridge-utils
   qemu-system-x86_64 --version
   ls -l /dev/kvm
   ```

4. Unpack and launch the QNX image. The documented default uses eight vCPUs and 4 GB of RAM. The launching terminal also serves as the serial console. [QNX QEMU quick start](https://www.qnx.com/developers/docs/qnxeverywhere/com.qnx.doc.target_images/topic/qsti_qemu/getting_started.html)

   ```sh
   source "$HOME/qnx800/qnxsdp-env.sh"
   cd "$HOME/qnx800/images/qemu"
   ./unpack_qemu_image.sh
   cd qemu
   mkqnximage --run
   ```

5. Read the guest IP from the display or run `ifconfig` on the guest console. From Linux, try `ssh qnxuser@GUEST_IP 'uname -a'`. The QNX image documentation lists `qnxuser` as the default user. With a custom QEMU launch using a user-mode network, add `hostfwd=tcp:127.0.0.1:2222-:22` to that network backend, then use `ssh -p 2222 qnxuser@127.0.0.1 'uname -a'`. Use your private development VM for the experiment. [QNX VM networking and SSH](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.utilities/topic/m/mkqnximage.html), [QEMU forwarding](https://www.qemu.org/docs/master/system/invocation.html)
6. The Go collector uses OpenSSH in batch mode. With an existing host SSH key, install its public key into the guest using `ssh-copy-id qnxuser@GUEST_IP`, or `ssh-copy-id -p 2222 qnxuser@127.0.0.1` for the forwarded address. Confirm that `ssh -o BatchMode=yes qnxuser@GUEST_IP 'uname -a'` succeeds before running the full acceptance suite. For the forwarded route, add `-p 2222` and use `qnxuser@127.0.0.1`.

## Build, run, and inspect the evidence

From the repository root in a new Linux terminal, with the guest still running:

```sh
source "$HOME/qnx800/qnxsdp-env.sh"
make probe
bash scripts/probe-qnx.sh qnxuser@GUEST_IP
```

For the forwarded connection, use `FAULTLINE_SSH_PORT=2222 bash scripts/probe-qnx.sh qnxuser@127.0.0.1`. The script rebuilds the programs so the compiler it records is the compiler it uses. It reports the path to the captured transcript, including commands, exit status from the target checks, `uname` output, and QEMU version if installed on the Linux machine running the script. The QNX release notes document an `uname` version discrepancy in some target images, so the script also records `qconn` package metadata when available. [QNX Everywhere release notes](https://www.qnx.com/developers/docs/qnxeverywhere/rel_notes.html)

| Check | Server behavior | Evidence required |
| --- | --- | --- |
| Healthy | Receive `41` and reply `42` | Both processes exit successfully and the client receives `42`. |
| SEND timeout | Wait 1,600 ms before calling `MsgReceive` | `MsgSend` returns `ETIMEDOUT` before the server attempts to receive, then the server's receive times out with no request. |
| REPLY timeout | Receive `41`, wait 1,600 ms, then attempt the reply | The server receives before the client times out. The subsequent `MsgReply` returns `ESRCH`. |

The client uses a 400 ms budget in all three cases. The assertions use the guest’s monotonic timestamps to determine whether the request was in SEND or REPLY when the timeout occurred. Elapsed milliseconds are observations. The test allows 20 ms of clock and measurement tolerance at the lower bound and requires timeout to precede the corresponding delayed server action.

## Why the channel flags matter

`MsgSend` starts in SEND if the server has yet to receive the message and moves to REPLY once the server has it. The client calls `TimerTimeout(CLOCK_MONOTONIC, _NTO_TIMEOUT_SEND | _NTO_TIMEOUT_REPLY, ...)` immediately before `MsgSend`. A QNX kernel call in between can disarm the one-shot timer. The client uses a side-channel connection so its connection ID lives outside the normal file descriptor range, then calls `ConnectDetach` after the request. [TimerTimeout](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/t/timertimeout.html), [ConnectAttach](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/c/connectattach.html)

The server requests disconnect pulses with `_NTO_CHF_DISCONNECT`. It calls `ConnectDetach` on the pulse’s server-side connection ID and never replies to a pulse. Leaving `_NTO_CHF_UNBLOCK` clear lets the kernel release a REPLY-blocked client on expiry. With that flag enabled, the kernel sends `_PULSE_CODE_UNBLOCK` and the client remains blocked until the server resolves the request with `MsgReply` or `MsgError`. Here the server performs a disposable read and can discard a delayed reply when `MsgReply` returns `ESRCH`. [ChannelCreate](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/c/channelcreate.html), [MsgReceive](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/m/msgreceive.html), [MsgReply](https://qnx.com/developers/docs/8.0/com.qnx.doc.neutrino.lib_ref/topic/m/msgreply.html)
