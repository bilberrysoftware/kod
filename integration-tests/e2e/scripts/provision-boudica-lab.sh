#!/usr/bin/env bash
# Provision three fresh Ubuntu 26.04 thin VMs for the Kod S07 lab on Boudica.
# Run from WSL Ubuntu on Boudica (needs qemu-img, cloud-localds, ssh-keygen):
#   bash provision-boudica-lab.sh
# Requires VMware Workstation Pro on the Windows host. This script only builds
# the lab directory, seeds, thin split VMDKs and VMX files; start the VMs with
# vmrun.exe as shown in the runbook. It never touches existing VMs or images.
set -euo pipefail

LAB="${LAB:-/mnt/d/AgentWork/kod-e2e-2027-01-01}"
SRC_IMAGE="${SRC_IMAGE:-/mnt/d/AgentWork/kod-kodoci-e2e-p521-2026-12-29/ubuntu-26.04-server-cloudimg-amd64.img}"
WIN_LAB_DIR="${WIN_LAB_DIR:-D:\\AgentWork\\kod-e2e-2027-01-01}"
# Verified NAT fallback settings on Boudica VMnet8 (bridged VMnet0 gave no traffic).
BASE_IP="${BASE_IP:-172.16.46.7}"
NETMASK="${NETMASK:-24}"
GATEWAY="${GATEWAY:-172.16.46.2}"
DNS_PRIMARY="${DNS_PRIMARY:-172.16.46.2}"
DNS_SECONDARY="${DNS_SECONDARY:-8.8.8.8}"

mkdir -p "${LAB}/ssh" "${LAB}/seed" "${LAB}/logs" "${LAB}/transfer"
if [ ! -f "${SRC_IMAGE}" ]; then
  echo "Source Ubuntu cloud image not found: ${SRC_IMAGE}" >&2
  exit 1
fi
if [ ! -f "${LAB}/ssh/id_ecdsa" ]; then
  ssh-keygen -t ecdsa -b 521 -N '' -f "${LAB}/ssh/id_ecdsa" -C kod-e2e-2027-01-01 >/dev/null
  chmod 600 "${LAB}/ssh/id_ecdsa" || true
fi
if [ ! -f "${LAB}/ubuntu-26.04-server-cloudimg-amd64.img" ]; then
  cp "${SRC_IMAGE}" "${LAB}/ubuntu-26.04-server-cloudimg-amd64.img"
fi

pub="$(cat "${LAB}/ssh/id_ecdsa.pub")"
for i in 1 2 3; do
  vm="kod-e2e-${i}"
  ip="${BASE_IP}${i}"
  mkdir -p "${LAB}/seed/${vm}"
  cat > "${LAB}/seed/${vm}/user-data" <<EOF
#cloud-config
hostname: ${vm}
manage_etc_hosts: true
users:
  - default
ssh_authorized_keys:
  - "${pub}"
ssh_pwauth: false
disable_root: true
EOF
  cat > "${LAB}/seed/${vm}/network-config" <<EOF
version: 2
ethernets:
  ens160:
    match:
      name: "en*"
    addresses:
      - ${ip}/${NETMASK}
    routes:
      - to: default
        via: ${GATEWAY}
    nameservers:
      addresses: [${DNS_PRIMARY}, ${DNS_SECONDARY}]
EOF
  cat > "${LAB}/seed/${vm}/meta-data" <<EOF
instance-id: ${vm}-002
local-hostname: ${vm}
EOF
  rm -f "${LAB}/seed-${i}.iso"
  cloud-localds --network-config="${LAB}/seed/${vm}/network-config" \
    "${LAB}/seed-${i}.iso" "${LAB}/seed/${vm}/user-data" "${LAB}/seed/${vm}/meta-data"
  if [ ! -f "${LAB}/${vm}.vmdk" ]; then
    qemu-img convert -O vmdk -o subformat=twoGbMaxExtentSparse \
      "${LAB}/ubuntu-26.04-server-cloudimg-amd64.img" "${LAB}/${vm}.vmdk"
  fi
  cat > "${LAB}/${vm}.vmx" <<EOF
.encoding = "UTF-8"
config.version = "8"
virtualHW.version = "22"
guestOS = "ubuntu-64"
displayName = "${vm}"
memsize = "8192"
numvcpus = "4"
cpuid.coresPerSocket = "4"
firmware = "bios"
svga.present = "TRUE"
mks.enable3d = "FALSE"
pciBridge0.present = "TRUE"
pciBridge4.present = "TRUE"
pciBridge4.virtualDev = "pcieRootPort"
pciBridge4.functions = "8"
pciBridge5.present = "TRUE"
pciBridge5.virtualDev = "pcieRootPort"
pciBridge5.functions = "8"
pciBridge6.present = "TRUE"
pciBridge6.virtualDev = "pcieRootPort"
pciBridge6.functions = "8"
pciBridge7.present = "TRUE"
pciBridge7.virtualDev = "pcieRootPort"
pciBridge7.functions = "8"
vmci0.present = "TRUE"
hpet0.present = "TRUE"
tools.syncTime = "TRUE"
tools.upgrade.policy = "manual"
powerType.powerOff = "soft"
powerType.reset = "soft"
powerType.suspend = "soft"
nvme0.present = "TRUE"
nvme0:0.present = "TRUE"
nvme0:0.fileName = "${vm}.vmdk"
nvme0:0.deviceType = "disk"
sata0.present = "TRUE"
sata0:0.present = "TRUE"
sata0:0.deviceType = "cdrom-image"
sata0:0.fileName = "${WIN_LAB_DIR}\\seed-${i}.iso"
sata0:0.startConnected = "TRUE"
ethernet0.present = "TRUE"
ethernet0.connectionType = "nat"
ethernet0.vnet = "VMnet8"
ethernet0.virtualDev = "e1000e"
ethernet0.addressType = "generated"
ethernet0.startConnected = "TRUE"
usb.present = "TRUE"
usb_xhci.present = "TRUE"
virtualHW.productCompatibility = "hosted"
svga.vramSize = "268435456"
EOF
done
echo "Lab files created under ${LAB}. Start VMs with vmrun.exe:"
echo "  vmrun.exe -T ws start \"${WIN_LAB_DIR}\\kod-e2e-1.vmx\" nogui"
echo "  vmrun.exe -T ws start \"${WIN_LAB_DIR}\\kod-e2e-2.vmx\" nogui"
echo "  vmrun.exe -T ws start \"${WIN_LAB_DIR}\\kod-e2e-3.vmx\" nogui"
