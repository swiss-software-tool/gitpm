# bpm - a bit-for-bit reproducible deb builder


This packages features a package builder focussed on two qualities: 
- it takes source from git repos
- upon re-running it, it produces bit for bit reproducible packages

It relies on ideas from the `nfpm`, and `fpm` package managers.

The hope was to produce minimal reproducible VM images, enough for
library certification by NIST.  These goals gradually faded into the
background.

## The package manifest

Is an extremely simple yaml file which records how to get the tasks done, as opposed to abstracting them. 



## An old roadmap for the project was 
- Lock toolchain (Go 1.25.4 via bootstrap; pin gzip/cpio/e2fsprogs
  versions in the factory container).
- Finish package reproducibility harness and build **batch-1 (10
  pkgs)** with double-build `cmp` + sha256 log. Publish
  `dist.SHA256` + manifests (repo).

**Day 3–4**
- Build **BusyBoot initramfs** deterministically; pin kernel; produce
  **busyboot.raw** and prove byte-stable rebuild (twice). Wire `bpm
  verify` logs into the VM build record.

**Day 5**
- Add `sst build-image` minimal command (Go) that drives A→B
  end-to-end from a single YAML. Prepare a short readme to accompany
  the lab evidence flow for cert bodies/labs.

SHORT PLAN: BPM NEXT STEPS
=========================

Goal
----
Make bpm the authoritative, deterministic Debian packager for our factories. Produce bit-reproducible .deb artifacts as canonical outputs, and support deterministic .rpm as a mechanical transformation (deb2rpm). Ensure full metadata, provenance, and build-dependency control so factories and recertification work reliably.

PRINCIPLES
----------
1. Single source of truth. .deb is canonical. All verification, signing, and provenance target the .deb.
2. Determinism everywhere. Every build must be reproducible byte-for-byte when inputs and environment are identical.
3. Minimal external runtime dependencies. bpm should not wrap fpm/nfpm during normal builds; learning from them is fine, but reimplement core writers in-house.
4. Fail-safe packaging. Prevent unintended removal/replacement of kernels or other critical packages by explicit checks and package renaming policies.
5. Auditability. Every package must carry an SBOM, signature, and a small manifest linking source -> build steps -> environment.

CORE WORK ITEMS (priority order)
--------------------------------
1) Deb writer: complete, deterministic, feature-complete
   - Implement direct .deb writer (ar + control.tar.* + data.tar.*) with:
     - deterministic timestamping (SOURCE_DATE_EPOCH)
     - deterministic uids/gids and ownership semantics
     - stable ordering of entries
     - controlled file modes and symlink handling
     - configurable compression method and level (gzip/xz/zstd) with deterministic settings
   - Control file support:
     - Package, Version, Section, Priority, Architecture, Essential, Depends, Pre-Depends, Recommends, Suggests, Conflicts, Replaces, Provides, Maintainer, Installed-Size, Homepage, Multi-Arch, Breaks, Built-Using, Source
     - support for maintainer scripts: preinst, postinst, prerm, postrm (with strict sandboxing and explicit opt-in)
   - Metadata:
     - support for Debian `shlibs`/symbols mapping where relevant
     - include optional provenance fields: VCS-Tag, VCS-Ref, Build-Command-Hash
   - SBOM and provenance:
     - add spdx/json or cyclonedx alongside package (or embedded in control.tar.gz)
   - Signing:
     - support dpkg-sig style or in-repo detached GPG signatures (choose consistent approach)

2) Deterministic build environment enforcement
   - Enforce/propagate these environment exports in bpm build runs (defaults, overridable):
     - SOURCE_DATE_EPOCH=0
     - TZ=UTC
     - LANG=C
     - LC_ALL=C
     - KBUILD_BUILD_TIMESTAMP=0
     - KBUILD_BUILD_USER=nobody
     - KBUILD_BUILD_HOST=sst
     - LDFLAGS="-Wl,--build-id=none"
     - STRIPFLAGS to produce consistent stripping
   - Ensure build scripts and Makefiles are wrapped so these variables are applied before invoking compilers/linkers.

3) Build-deps in YAML manifest
   - Add explicit build-deps stanza to manifest:
     - packages to install (apt, dnf, pacman, or minimal toolchain)
     - optional ability to use a minimal container image or static chroots
   - Allow optional per-step sandbox/privilege hints (e.g., run in-user, requires-sudo)

4) Build strategy and step execution model
   - Two execution modes:
     A) in-source builds (default, robust): run package's native build/install commands, detect install target and capture installed files into an overlay, then package overlay
     B) buildroot/overlay builds (alternative): run with BUILDROOT overlay when upstream supports checkinstall-style or DESTDIR installs
   - Detect and prefer `make install DESTDIR=...` or `python setup.py --root=... install` flows. Fall back to filesystem monitoring when necessary.
   - Always record the exact commands executed and embed a compact script in the package provenance.

5) Deb2rpm converter (deterministic)
   - Implement a deterministic converter that:
     - extracts .deb control metadata and maps to RPM headers
     - maps Depends/Provides/Conflicts/Replaces to RPM equivalents with sane defaults
     - translates maintainer scripts into rpm scriptlets (with warnings where exact semantics differ)
     - embeds SBOM/provenance into RPM tags or an attached file
     - preserves payload compression choices or recompress deterministically
   - Make converter opt-in and auditable. Use it to produce reproducible RPMs for distribution/testing.

6) Reverse importer (rpm2deb) — lower priority
   - Implement a pragmatic importer for RPMs to .deb when needed:
     - extract payload -> create data.tar
     - map important headers -> control fields
     - flag unsupported features (triggers, complex SELinux labels, RPM macros)
   - Use for transient compatibility, not as canonical upstream source.

7) Verification and QA
   - Implement multiple verification layers:
     - bytewise compare of data.tar.* and control.tar.* across builds
     - compare busybox (or binaries) with sha256 and cmp -l output
     - verify absence of build-ids, embedded paths, timestamps
     - SBOM <> contents consistency check
   - CI: deterministic build job that re-runs build twice and compares outputs bit-for-bit; fail on any mismatch.
   - Local tooling: ar+tar checks, control/data extraction helpers, and a small suite of "repro-check" rules.

8) Packaging semantics coverage audit (fpm/nfpm study)
   - Produce a short mapping table: all meaningful fpm/nfpm fields -> deb control fields + rpm headers + bpm manifest fields.
   - Identify fields we must support immediately vs optional extras.
   - Implement a test matrix of packages that exercise metadata (depends, alternatives, scripts).

9) Safety and package replacement guards
   - By default, prevent installing packages that would remove running kernels or critical system packages.
   - Implement package renaming policy (prefix with sst- when building for test installs) or explicit override flag for destructive operations.
   - Make bpm generate a simple diff of apt remove operations for any candidate install so human can confirm.

10) UX and developer ergonomics
    - Improve manifest authoring: schema for source (git, tarball, archive), fetch, patches, build-steps, build-deps, env, install-method
    - Provide “bpm debug” mode that outputs expanded commands, environment, and simulated DESTDIR layout without mutating host.
    - Provide helper subcommands to inspect resulting .deb internals and provenance.

OPTIONAL / NICE-TO-HAVE
----------------------
- Support for reproducible compression algorithms (zstd with defined level) for both control and data streams.
- Support for reproducible udeb/minideb variants (for installers).
- Support for reproducible multi-arch packages (Multi-Arch: foreign, same).
- Integrate attestation (in-toto, TUF) for build provenance.
- Generate deterministic changelogs from VCS tags/commit messages.
- Automated patch discovery: detect upstream packaging steps from distro packages (Debian/RPM source packages) and suggest manifest adjustments.

RISK AREAS & MITIGATIONS
-----------------------
1. Upstream build scripts that embed timestamps/user/host info
   - Mitigate by wrapping builds with enforced env and by patching or filtering outputs (strip build-ids).
2. Packages that refuse DESTDIR style installs
   - Fallback to filesystem monitoring (install to temporary container, record added files) and then build data.tar from snapshot.
3. Maintainer scripts with privileged operations
   - Treat scriptlets as high-risk: require explicit opt-in, run in sandbox, and record outputs.
4. Kernel or system-critical replacements
   - Prevent accidental dpkg -i of packages that remove linux-image, grub, initramfs unless explicitly allowed.

TEST SUITE (minimum)
--------------------
1. Minimal C program that builds reproducibly -> .deb
2. busybox: full build, two runs, byte-equals .deb and produced binary
3. Python wheel -> install into overlay -> .deb
4. npm binary wrappers (node_modules) -> packaged with deterministic node_modules hash
5. convert produced .deb -> .rpm and validate payload and mapped metadata
6. Round-trip rpm2deb on a simple rpm and compare payload

DEPLOYMENT / CI
---------------
- Make a canonical builder image (ubuntu: minimal) with pinned apt versions and a deterministic toolchain.
- CI job: build package twice in separate ephemeral runners, compare archives and data/control payloads bitwise.
- Store artifacts, SBOMs, and attestation in factory artifact store.

YOUR SPECIAL AMBITIONS (deb-based Alma)
---------------------------------------
If the intent is to deliver a Debian-derived Alma-like distro:
- Technical feasibility: you can deliver userland and packages as .deb and create an installer and base image. However:
  - RHEL/Alma ecosystem expects RPM tooling, SELinux policies, and RPM-specific packaging idioms. Many services and vendor tooling assume RPM metadata.
  - To “scare Red Hat” you need robustness, updates, kernel packaging, signed repositories, installer, and long-term maintainability.
- Practical path:
  1. Master deterministic .deb factory and a deb2rpm converter that reliably produces RPMs for compatibility and drivers.
  2. Build a minimal upstream-compatible base image, installer, and repository infrastructure (apt repo, signed).
  3. Provide an rpm-compatible mirror via deb2rpm for RHEL-ecosystem consumers.
  4. Offer signed kernels and driver packages that work across both ecosystems (this is the hard engineering and support cost).
- Legal/compatibility note: ensure you respect trademarks and licensing; delivering a distro branded like Alma/RedHat carries legal and social implications. Technical disruption is possible; do it by quality and convenience rather than outright mimicry.

NEXT 7-DAY ACTIONS (practical)
-----------------------------
1. Finalize and land deterministic deb writer (unit tests) — 2 days.
2. Enforce default reproducibility env in bpm runner and document overrides — 1 day.
3. Implement build-deps schema and basic installer into CI builder image — 1 day.
4. Implement basic deb2rpm converter proof-of-concept and test on busybox .deb -> .rpm — 2 days.
5. Add CI reproducible-build job for busybox and one other package — 1 day.

CONCLUSION
----------
Focus on making .deb flawless, deterministic, and auditable. Use a deterministic deb2rpm converter to cover RPM ecosystems. Build safety checks to avoid destructive installs and a small, strict manifest language to capture build-deps and steps. Once .deb is rock-solid, scale to multi-package factories and the more ambitious distro-level play.

##  interesting goals:

- create git-zfs, git-lfs repos that contain the complete build environments
- let bpm first "take on" the go package world
- with an agent transform SRPM's in to repo's with submodules and patches on branches etc, including the build environment to create: "current Linux"
- 
