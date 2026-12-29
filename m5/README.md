# Nomad v1.6.2 on Apple Silicon

**Local result: pass on an M3 Pro. M5 Pro validation is pending.** The candidate is intended for an isolated hardware test. Use the artifact from commit `2f72f08` to reproduce the results below.

The `main` branch is a source snapshot of [Nomad v1.6.2](https://github.com/hashicorp/nomad/tree/73e372ad94033db2ceaf53468b270a31544c23fd). Its Git tree matches the upstream tag. The original history was omitted. Review changes with `git diff origin/main...HEAD` after cloning the PoC branch.

## Review

| Item | Official Darwin ARM64 | Initial build | Reviewed build |
| --- | --- | --- | --- |
| Nomad | 1.6.2 | 1.6.2+m5poc | 1.6.2+m5poc.4 |
| go-m1cpu | v0.1.6 | v0.2.1 | v0.2.4 |
| Go compiler | 1.21.0 | 1.25.5 | 1.26.12 |
| Automatic CPU shares on M3 Pro | 40,824 | 40,824 | 40,824 |
| Explicit 50,000 override | 50,000 | 50,000 | 50,000 |
| Local jobs against a v1.5.0 server | Pass | Pass | Pass |

The [initial fix](https://github.com/shoenig/go-m1cpu/blob/v0.2.1/cpu.go) guards against a null Core Foundation reference. The same revision has an incomplete format string for the chip generation and uses voltage state 1 for the second cluster. [v0.2.4](https://github.com/shoenig/go-m1cpu/blob/v0.2.4/frequency.go) selects state 22 on M5 Pro/Max and converts frequencies reported in kHz. Its Go module requires Go 1.26. In the official and reviewed binary module lists, the only other version changes were go-cmp v0.5.9 to v0.7.0 and shoenig/test v0.6.7 to v1.13.2. Nomad v1.6.2 and go-m1cpu v0.2.4 both carry MPL 2.0.

A race run exposed concurrent writes by two AWS fingerprint tests to a shared CPU counter. A targeted regression test reproduced a read/write race with the original module versions. Commit `6570a14` makes access atomic. It preserves the existing capacity calculation. The Darwin tests now call the v1.6.2 APIs, check the total, and allow higher second-cluster counts and frequencies. No scheduler, RPC, job format or server configuration changes were made.

The candidate uses CGO, the official release tags and a macOS 15.0 minimum deployment target. The stock binary declares 12.0. The test machine ran a newer OS. The local signature is ad hoc. The build has no Developer ID signature or notarization.

## Reproduce the local tests

Use an unprivileged account on an Apple Silicon Mac with Go, Xcode Command Line Tools and Python 3.

```sh
export GOTOOLCHAIN=go1.26.12
./m5/build.sh
go mod verify
go vet -mod=readonly ./helper/stats ./client/stats ./client/fingerprint ./drivers/rawexec ./m5/cpucheck
go test -mod=readonly -count=1 -tags=ui,codegen_generated,release,netcgo ./client/stats ./helper/stats ./client/fingerprint github.com/shoenig/go-m1cpu ./drivers/rawexec
go test -mod=readonly -race -count=3 -shuffle=on ./client/stats ./helper/stats ./client/fingerprint github.com/shoenig/go-m1cpu
```

All commands passed on the review machine. The go-m1cpu tests include M5 Pro model parsing, second-cluster selection and frequency conversion with synthetic inputs. The client checks found 6 cores at 4,056 MHz and 6 at 2,748 MHz on the M3 Pro.

For the comparison, extract the official Darwin ARM64 archives into separate folders. The archive SHA-256 values checked against the publisher's checksum lists were:

```text
70179b8dde761e3d8e2587b474d64f49240100a0d23070c79bc073bb8f31b7ab  nomad_1.5.0_darwin_arm64.zip
a45b015c01ad96631dad83959c1533d64afa0414a2de92d3b3166ba8180656a9  nomad_1.6.2_darwin_arm64.zip
```

Run the following on the local M3 test machine. The old binaries may crash on M5.

```sh
set -e
for client in bin/upstream/1.6.2/nomad bin/m5/nomad; do
  for cpu in 0 50000; do
    python3 m5/local_e2e.py bin/upstream/1.5.0/nomad "$client" --compute "$cpu"
  done
done
```

Each run starts separate local server and client processes on loopback with ACLs, temporary state and only the raw_exec driver. It checks registration, eligibility, core count, CPU shares, normal completion, four parallel allocations, exit 7 on purpose, recovery, client restart with the same ID, output and job purge. Each run checks eight allocations, including the expected failure. The final archive was extracted and its client passed both configurations. The CPU override can hide incorrect detection, so the automatic check matters.

## Next hardware check

Extract the private candidate archive into a new empty directory on one M5 Pro and run `./check-mac.sh` there. It checks the hashes, runs the version command, compares both core groups with macOS, and rejects zero or implausible frequencies. It starts no agent. Confirm the reported model is M5 Pro and inspect the total even if the script exits successfully.

Further validation requires an isolated M5 agent with its actual configuration, mTLS and a representative VM workload, including cancellation, cleanup, restart and sustained load. No production rollout, hardware certification, full upstream suite, vulnerability assessment or legal sign-off is implied.
