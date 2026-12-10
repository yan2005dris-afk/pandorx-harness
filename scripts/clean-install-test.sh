#!/bin/sh
# scripts/clean-install-test.sh
# Automated clean-environment install verification (PDD clean-install-test, Issue #147, S1..S5)
set -eu

IMAGE_NO_AGENTS="pandorx-clean-test:no-agents"
IMAGE_WITH_AGENTS="pandorx-clean-test:with-agents"
CONTAINER_PREFIX="pandorx-clean-run"

cleanup() {
    exit_code=$?
    echo "==> Cleaning up temporary test containers..."
    # Kill and remove any running container started by this run
    for c in $(docker ps -a -q --filter "name=${CONTAINER_PREFIX}" 2>/dev/null || true); do
        docker rm -f "$c" >/dev/null 2>&1 || true
    done
    if [ "$exit_code" -ne 0 ]; then
        echo "==> clean-install-test FAILED (exit code: $exit_code)"
    fi
}

trap cleanup EXIT INT TERM

echo "==> Step 1: Verifying host isolation requirements (S4)..."
# Host $HOME/.pandorx must not be mounted or read
HOST_PANDORX="${HOME:-}/.pandorx"
echo "Host pandorx state dir is: ${HOST_PANDORX}"

# Function to check container mounts and enforce S4
assert_isolation() {
    container_id="$1"
    mounts=$(docker inspect --format '{{range .Mounts}}{{.Source}} -> {{.Destination}}{{println}}{{end}}' "$container_id")
    if [ -n "$mounts" ]; then
        if [ -n "${HOST_PANDORX}" ] && echo "$mounts" | grep -F "${HOST_PANDORX}" >/dev/null 2>&1; then
            echo "ERROR (S4 violation): Host .pandorx directory is mounted in container!" >&2
            return 1
        fi
        if [ -n "${HOME:-}" ] && echo "$mounts" | grep -F "${HOME}" >/dev/null 2>&1; then
            echo "ERROR (S4 violation): Host HOME directory is mounted in container!" >&2
            return 1
        fi
    fi
    return 0
}

echo "==> Step 2: Building docker images (S1, S3)..."
echo "--> Building ${IMAGE_NO_AGENTS}..."
docker build --target no-agents -t "${IMAGE_NO_AGENTS}" .

echo "--> Building ${IMAGE_WITH_AGENTS}..."
docker build --target with-agents -t "${IMAGE_WITH_AGENTS}" .

run_variant_test() {
    variant="$1"
    image="$2"
    expect_agents="$3" # "none" or "detected"
    container_name="${CONTAINER_PREFIX}-${variant}-$$"

    echo "=========================================================="
    echo "Running clean-install test for variant: ${variant}"
    echo "Image: ${image}"
    echo "=========================================================="

    # Start container detached with empty HOME and no host mounts
    cid=$(docker create --name "${container_name}" "${image}" sleep 300)

    # Verify S4 isolation on container
    if ! assert_isolation "${cid}"; then
        echo "FAIL <isolation>: Host mounts detected for variant ${variant}" >&2
        return 1
    fi

    docker start "${cid}" >/dev/null

    # Helper to run inside the container
    in_container() {
        docker exec -t "${cid}" "$@"
    }

    echo "--> [${variant}] Running: go build verification (binary build check)..."
    # S1 & S2 check: pandorx executable exists and is runnable
    if ! in_container pandorx version >/dev/null 2>&1; then
        echo "FAIL <version>: pandorx binary failed to run in variant ${variant}" >&2
        return 1
    fi

    echo "--> [${variant}] Step: pandorx version"
    in_container pandorx version

    echo "--> [${variant}] Step: pandorx agent detect"
    detect_output=$(in_container pandorx agent detect)
    echo "${detect_output}"

    if [ "${expect_agents}" = "none" ]; then
        # S3 check: verify that no agent is installed
        if echo "${detect_output}" | grep -E "status:[[:space:]]+installed" >/dev/null 2>&1; then
            echo "FAIL <agent detect>: Expected no agents installed in ${variant}, but found some." >&2
            return 1
        fi
    else
        # S3 check: verify that claude and opencode are detected as installed
        if ! echo "${detect_output}" | grep -A 2 "claude" | grep -E "status:[[:space:]]+installed" >/dev/null 2>&1; then
            echo "FAIL <agent detect>: Expected claude to be installed in ${variant}" >&2
            return 1
        fi
        if ! echo "${detect_output}" | grep -A 2 "opencode" | grep -E "status:[[:space:]]+installed" >/dev/null 2>&1; then
            echo "FAIL <agent detect>: Expected opencode to be installed in ${variant}" >&2
            return 1
        fi
    fi

    echo "--> [${variant}] Step: pandorx setup (non-interactive path / manual note)"
    # pandorx setup is an interactive Bubble Tea TUI.
    # Check that calling pandorx setup --help works non-interactively without error.
    if ! in_container pandorx setup --help >/dev/null 2>&1; then
        echo "FAIL <setup>: pandorx setup --help failed in ${variant}" >&2
        return 1
    fi
    echo "Note: pandorx setup interactive TUI requires a TTY and user input (documented manual step)."

    echo "--> [${variant}] Step: pandorx apply --dry-run"
    # apply --dry-run in a clean machine without agents chosen returns ErrNoAgentChosen (exit code 1).
    # We verify that --dry-run flag is accepted and reports the correct failure or report without crashing.
    apply_status=0
    apply_output=$(in_container pandorx apply --dry-run 2>&1) || apply_status=$?
    echo "${apply_output}"
    # In a clean environment with no agent chosen, pandorx apply exits 1 with "apply: no agent was chosen"
    if [ "$apply_status" -ne 0 ]; then
        if ! echo "${apply_output}" | grep "no agent was chosen" >/dev/null 2>&1; then
            echo "FAIL <apply --dry-run>: unexpected error in ${variant}" >&2
            return 1
        fi
        echo "pandorx apply --dry-run handled cleanly (expected ErrNoAgentChosen in fresh environment)."
    fi

    echo "--> [${variant}] Step: pandorx sync --dry-run"
    # sync --dry-run reports synchronization without writing anything and exits 0
    if ! in_container pandorx sync --dry-run; then
        echo "FAIL <sync --dry-run>: failed in ${variant}" >&2
        return 1
    fi

    docker rm -f "${cid}" >/dev/null 2>&1 || true
    echo "PASS: Variant ${variant} completed successfully."
    return 0
}

# Run both variants
echo "==> Step 3: Testing variant 'no-agents' (S2, S3)..."
run_variant_test "no-agents" "${IMAGE_NO_AGENTS}" "none"

echo "==> Step 4: Testing variant 'with-agents' (S2, S3)..."
run_variant_test "with-agents" "${IMAGE_WITH_AGENTS}" "detected"

echo "=========================================================="
echo "ALL CLEAN INSTALL TESTS PASSED: PASS"
echo "=========================================================="
exit 0
