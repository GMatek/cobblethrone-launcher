# Third-party notices and license review

Review date: 2026-11-30. Source baseline: CobbleThrone Launcher 0.2.4.

## Code included in this repository / resulting launcher

| Component | Use | License and retained notices |
| --- | --- | --- |
| Original CobbleThrone launcher Go code, tests and new Python build/audit scripts | Application | MIT; `LICENSE`. Copyright (c) 2026 Matheus Gierak. |
| Go runtime and standard library | Compiled into EXE; tested with Go 1.26.8 | BSD-3-Clause; `LICENSES/Go-BSD-3-Clause.txt`, additional grant in `LICENSES/Go-PATENTS.txt`. |
| Go standard-library vendored golang.org/x packages | Toolchain-provided implementation code | Original BSD license/patent notices retained under `LICENSES/Go-vendor-*`. |
| github.com/akavel/rsrc v0.10.2 | Build tool generating Windows icon resources, not linked as an application library | MIT; unmodified upstream sources in `third_party/rsrc`, including `LICENSE.txt`, `AUTHORS`, `README.txt`. Tests/testdata omitted. No external module dependencies. |
| Python 3 standard library | Runs build/audit scripts, not distributed in EXE | Provided by the user's Python installation; Python itself is not copied into this repository. |

The original application imports only Go standard-library packages. No copied
Prism implementation or linked GPL library was identified. The permissive Go
and rsrc licenses do not prevent licensing the original launcher code under MIT;
their copyright, attribution and disclaimer requirements remain in effect.
This finding assumes the project owner holds the rights to the original code.
The repository does not establish historical authorship or rights to supplied art.

All included license notices are also embedded in the EXE. Export them using
`Cobblethrone.exe --licenses LICENSES.txt`. The release ZIP includes `LICENSES.txt`.
Changing this project's LICENSE does not relicense third-party components.

## External programs and content — not bundled in the public EXE

**Prism Launcher 11.1.1** is a separate application downloaded from its publisher
after launch, checked against a pinned SHA-256, extracted without removing its
files, and invoked through its command-line interface. Its code is GPL-3.0-only;
its own logo/assets are CC BY-SA 4.0. No Prism source, executable, DLL, logo or
API credentials are copied into this repository. The upstream GPL text is
retained in `LICENSES/PrismLauncher-GPL-3.0.txt` as a reference. This project is
not Prism Launcher and is not endorsed by it. Any future redistribution or
modification of Prism must preserve its own license/source obligations.

**Minecraft, Java, Fabric Loader, Fabric API and the RPG client** are not copied
into this source distribution or embedded in the generated EXE. Public pack
metadata contains file hashes, versions and mod identifiers only. Runtime
downloads have their own licensing; this project's MIT grant does not cover
them. The RPG client's source/license has not been published by this extraction.

**CobbleThrone PNG/ICO and brand** are separate from MIT: see
`branding/LICENSE.md`. Ownership and public redistribution rights need the
owner's review. `--without-branding` omits PNG/ICO from the generated EXE.

## Primary sources checked

- Go 1.26.8 license: https://github.com/golang/go/blob/go1.26.8/LICENSE
- Go patent grant: https://github.com/golang/go/blob/go1.26.8/PATENTS
- rsrc v0.10.2: https://github.com/akavel/rsrc/tree/v0.10.2
- Prism 11.1.1 license and attribution: https://github.com/PrismLauncher/PrismLauncher/blob/11.1.1/README.md#license
- Prism source and GPL text: https://github.com/PrismLauncher/PrismLauncher/tree/11.1.1
- MIT reference text: https://opensource.org/license/mit

## Free signing is a separate review

MIT licensing does not add Authenticode to the EXE. SignPath Foundation has its
own admission, open-source, build provenance and release requirements:
https://signpath.org/terms . The reserved graphics, runtime downloads, and
replacement of a local build by an official channel build must be disclosed to
the signing provider. This local preparation does not claim eligibility or
approval and does not publish/sign a release.
