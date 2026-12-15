#!/usr/bin/env bash
# Runs the Zurich bot's GitHub Actions jobs in Docker on this machine, for when
# gemeinderat-zuerich.ch does not answer GitHub's own runners. See SETUP.md.
#
# Every job gets a fresh container and a single-use registration. Nothing is
# mounted into it. It is Linux because the workflow's vote-log step relies on
# GNU cp and bash 4, which macOS does not ship.
set -euo pipefail

image=${ZH_RUNNER_IMAGE:-ghcr.io/actions/actions-runner:2.339.0}
label=${ZH_RUNNER_LABEL:-zh-local}
repo=$(gh repo view --json nameWithOwner -q .nameWithOwner)
runner_id=""
name=""

# GitHub removes a single-use runner itself once it has run a job, so a failure
# to find it here is expected.
cleanup() {
  [ -z "$name" ] || docker rm -f "$name" >/dev/null 2>&1 || true
  [ -z "$runner_id" ] || gh api -X DELETE "repos/$repo/actions/runners/$runner_id" >/dev/null 2>&1 || true
  name=""
  runner_id=""
}
trap cleanup EXIT
trap 'exit 130' INT TERM

docker image inspect "$image" >/dev/null 2>&1 || docker pull "$image"

while true; do
  name="$label-$(date +%s)"
  if reply=$(gh api -X POST "repos/$repo/actions/runners/generate-jitconfig" \
    -f name="$name" -F runner_group_id=1 -f "labels[]=$label" \
    -q '"\(.runner.id) \(.encoded_jit_config)"'); then
    runner_id=${reply%% *}
    echo "$(date '+%F %T') $name waiting for a job"
    # Passed by name, so the registration does not show up in the process list.
    ACTIONS_RUNNER_INPUT_JITCONFIG=${reply#* } docker run --rm --name "$name" \
      -e ACTIONS_RUNNER_INPUT_JITCONFIG "$image" /home/runner/run.sh ||
      echo "$(date '+%F %T') $name exited with an error" >&2
  else
    echo "$(date '+%F %T') could not register a runner" >&2
  fi
  cleanup
  # Keeps a lost connection from turning into a tight loop.
  sleep 15
done
