# The images a stack runs are scanned on their machine, by a container that holds only a copy

Builds on ADR 0032 and ADR 0421. Settles where a vulnerability scan runs, with what, and what it may take.

A stack runs for months on an old base image with known holes, and nobody sees them until an audit. A scanner reads files a
stranger may have packed, on a machine that also runs people's apps, and scanners themselves have been shipped poisoned.

Decision: the machine's runner scans, with Grype (Apache 2.0) in a container pinned by digest in `internal/runner/imagescan.go`.

- **It gets a copy and nothing else.** `docker save` is unpacked straight into a volume of the scan's own container, so an
  image that was only ever built on that machine is scanned like any other, and no image leaves its machine. The container that
  sees the image has no network, no Docker socket, no variable or volume of the stack, a read-only root and no capabilities.
  The one that downloads the list has a network and no image.
- **The list lives on the machine.** Its own volume, named by when it was fetched, 4 GB. It is fetched at most once a day into a
  new volume that replaces the old one once whole, so a fetch that fails or is killed leaves the older list in use. A scan says
  how old its list was, and why it is no newer; without any list the scan fails, and never reads as clean.
- **What it may take.** One scan per machine, one image at a time, 1 GB of memory, one core at a low share, 10 minutes an image
  and 30 in all, and first in line when the kernel ends something for memory. It does not start with less than 1 GB of memory
  free, or for an image Docker counts as more than 10 GB. Fetching the list needs 10 GB of disk free.
- **The free disk is watched, not worked out.** Docker may count an image packed, and an archive in one can unpack to any size.
  So the disk Docker keeps its volumes on is read four times a second while a scan or a fetch writes, and the work is ended and
  its files removed once less than 2 GB is free. Twice the image's size and those 2 GB are only what it takes to start. A
  machine whose free disk can't be read there, as with Docker Desktop, is not scanned.
- **Out of time, it keeps what it read.** The images it did not get to are named, and the stack's next scan starts with them.
- **A deploy comes first.** A runner that builds or deploys refuses a scan, and one that is scanning ends it and waits until its
  container and copy are gone before the deploy begins. The scan is asked for again ten minutes later. No finding ever stops a
  deploy.
- **It cleans up after itself.** Containers go with `--rm`, with their volume, and carry a label on nothing else; a runner that was
  killed mid-scan removes what is left as it starts. Turning scans off removes the scanner and the list from every connected
  machine.
- **Off until someone who may change the instance's settings turns it on**, since it downloads to every machine. For the same
  reason `image_scans` on `instance_update` is asked for by a token with ask-first tools, on and off alike. Then each stack is
  scanned once a day and a minute after a deploy of it. Branch copies are not: they are short-lived and run what their stack does.

Known limits: a machine that is away while scans are turned off keeps the list until someone removes its `nexul-scan-list-`
volume. A runner on Docker older than 25, whose saved image is no layout the scanner reads from a folder, says so. Two runners on
one machine take turns only when they share a state directory.

Rejected: Trivy, whose releases were poisoned in March 2026; a mounted Docker socket, which is root on the machine; scanning on the
server, which would move every image there; the image saved to a file first, which is a second copy on a small disk.

Decided 2026-12-23.
