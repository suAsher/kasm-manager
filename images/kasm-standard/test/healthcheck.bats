#!/usr/bin/env bats

setup() {
  export PATH="$BATS_TEST_DIRNAME/..:$PATH"
}

@test "fails when the web listener is absent" {
  run "$BATS_TEST_DIRNAME/../healthcheck.sh"
  [ "$status" -ne 0 ]
}

@test "passes when supervisor reports required programs running and 6901 responds" {
  export SUPERVISORCTL_FIXTURE="$BATS_TEST_DIRNAME/fixtures/all-running.txt"
  export HTTPS_CHECK_FIXTURE=ok
  run "$BATS_TEST_DIRNAME/../healthcheck.sh"
  [ "$status" -eq 0 ]
}

@test "fails when supervisor reports a stopped program" {
  export SUPERVISORCTL_FIXTURE="$BATS_TEST_DIRNAME/fixtures/stopped-program.txt"
  export HTTPS_CHECK_FIXTURE=ok
  run "$BATS_TEST_DIRNAME/../healthcheck.sh"
  [ "$status" -ne 0 ]
}
