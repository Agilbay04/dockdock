# Security posture

## Trust boundaries

Docker access can confer host-level privileges, depending on engine configuration. dockdock is an operator interface, **not a security boundary or sandbox**. Use a trusted Docker CLI, endpoint, context and workload. Compose files, build contexts, image references and commands can execute code or alter infrastructure after approval. Do not grant Docker access merely to run a dashboard.

Commands use argument arrays rather than a host shell. Mutations require explicit captured-target approval; endpoint and identity revalidation reduce accidental retargeting but cannot eliminate concurrent changes by another Docker client. Cancellation/timeout does not prove rollback. No global prune or force-removal workflow is provided.

## Sensitive content

Resource inspect/list output is whitelisted; arbitrary environment/label/raw inspect output is not displayed. **Opt-in application logs and raw Compose source can contain credentials**, including in terminal scrollback, screenshots or screen recordings. Rendering controls are sanitized, not the semantic secrets in text. Do not attach raw logs, `.env`, Compose files, registry metadata or inspect dumps to public issues.

Explicit source associations persist only approved name/endpoint/path metadata in the OS user-config directory. Source preview/read/save require a validated binding. Existing raw source requires regular, non-symlink UTF-8 files and bounded size; Save checks conflicts and preserves Unix permission bits. No-op Save preserves file identity. Save is not hostile-writer atomic compare-and-swap, and ACLs/xattrs/ownership are not copied. Use private trusted local directories. Private Unix-style registry checks remain enforced; Windows ACL/persistence behavior is not yet verified.

## Local filesystem and crash limits

The intended local threat model assumes the user's account and working directories are trusted. A hostile process with the same account can replace approved paths, race validation or modify staged executables; these guards are not protection against a compromised user identity.

Existing-file Save performs checks followed by rename, **not a hostile-writer atomic compare-and-swap**. A concurrent writer can still race the final check/rename window. Creating a new Compose directory, YAML file and registry binding touches multiple objects; those writes are **not one crash-atomic transaction**. Process/OS failure or a late durability/readback error can leave partial files or metadata. Inspect the reported paths and state before retrying; an error is not proof that nothing was saved. Never remove unrelated files to recover a failed Create.

Installers bind optional SHA256 verification and payload decoding to the same bounded artifact snapshot rather than hashing one pathname read and executing another. This prevents the tested source-replacement checksum bypass; it does not authenticate an independently untrusted checksum, defend the entire install directory against a hostile same-user process, or replace OS signature policy.

## Distribution and platform limits

Download artifacts and reviewed helpers from the [official releases](https://github.com/Agilbay04/dockdock/releases/latest), keeping all files on the same version. Only execute trusted artifacts: installers execute `--version` before promotion. Compare archive hashes with `SHA256SUMS`; checksums from the same official origin detect corruption but do not independently authenticate a release or protect against compromise of that origin. Assets are unsigned and macOS builds are not notarized. Do not bypass Gatekeeper, SmartScreen or PowerShell policy to run an untrusted download.

Cross-compilation is not native runtime verification. Hosted Linux/macOS unit, race, vet and Unix installer checks pass. Hosted native Windows build/PowerShell installer smoke also passes, covering raw/ZIP installation, explicit upgrades, hidden paths and junction rejection. These results do not validate native macOS/Windows Docker/TUI behavior, Windows private-registry ACLs, or full filesystem durability. Windows application security-suite coverage remains pending; installer smoke is not a substitute.

## Reporting

Do not publish exploit details or secrets in public issues. Use the repository's private security advisory reporting facility **if enabled**; otherwise contact the maintainer privately through an available GitHub contact channel before sharing sensitive details. No private-reporting facility or response-time commitment is claimed until configured. Report version/OS, a redacted reproduction and expected impact; never include real credentials or private workloads.
