# Developer disk-guard fixtures (B1169)

Shared review, hook and journey repositories set `land.min_free_gb: 0` so their
CLI tests do not depend on the host's free space. The product default remains
15 GB. Child CLI environments clear `CODE_FORGE_RUN_ID` so they cannot join
the lane run.
The rule holds for every scratch repository whose test starts the built CLI, also
outside these shared ones: `b884Config`, the repository of `b882_test.go` and the
documentation examples of `help_reference_test.go` set it too (B1434).

Product disk measurements read no test environment variables. Tests in package
`diskguard` replace the unexported `freeBytes` probe and restore it with
`t.Cleanup`. `TestB1169FakeLowDisk` reports exactly 1 GB on a missing path,
checks refusal at 15 GB, and checks that a zero threshold passes without
measuring the disk. The missing path makes the regression independent of host
free space on both sides of the proof.

Cmd tests use the package-local `diskCheck` and `diskFree` seams. The legacy
B961 test harness environment input is interpreted only in `_test.go` code;
it has no effect on shipped CLI binaries. `TestB1169ReviewFixtureLowDisk`
replaces `diskFree` with a 1 GB fake, verifies the default doctor failure row,
then loads the shared fixture configuration and verifies its disk row is disabled.
The hook and journey tests use the shipped binary with that configuration;
they do not inject a disk override into child processes.

`TestB1169HookFixtureLowDisk` replaces `diskCheck` with a 1 GB fake, verifies
default refusal and the fixture opt-out, then starts and ends a real child CLI
run using the shared fixture. The package guard assertion lives in
`TestB1169FakeLowDisk`. No child-process
free-space override remains: a zero threshold returns before any measurement,
so hook and journey run starts also work when the host has zero free bytes.
The package tests separately exercise the enabled guard with fake low disk.
