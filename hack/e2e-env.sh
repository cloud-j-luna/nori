# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# The cluster the e2e scripts run against and the fixture they expect on it.
# The defaults name objects in the maintainers' own kind cluster; set each of
# these in the environment to an object in yours. See docs/development.md.
# shellcheck shell=bash

: "${E2E_KUBECONFIG:=$HOME/.kube/config}"
: "${E2E_CONTEXT:=kind-kind}"

# Actors that must exist, each checked row by row against kubectl ate.
: "${E2E_ACTORS:=luna mars orion atlas}"
# Never suspended or resumed, so its row is the stable anchor for checks.
: "${E2E_UNTOUCHABLE:=atlas}"
# A filter that matches exactly one actor in the whole cluster, and that actor.
: "${E2E_FILTER:=mar}"
: "${E2E_FILTER_MATCH:=mars}"
# A template with a secret env value that describe must redact.
: "${E2E_SECRET_TEMPLATE:=opencode-server}"
: "${E2E_SECRET_ENV:=OPENCODE_SERVER_PASSWORD}"
# The actor e2e-mutating suspends and resumes.
: "${E2E_ROUND_TRIP_ACTOR:=mars}"
# The template whose suspended actors e2e-mutating resumes when no worker has
# room for them.
: "${E2E_NO_ROOM_TEMPLATE:=opencode-agent}"
# The WorkerPool e2e-mutating scales up by one worker and back down.
: "${E2E_SCALE_POOL:=opencode-workers}"
# How long e2e-mutating waits for a suspend's snapshot to upload before it
# reverts the actor, which loses nothing once the upload is done. atelet
# uploads about --snapshot-upload-delay, 5 minutes by default, after the
# suspend.
: "${E2E_UPLOAD_WAIT:=420}"
# 1 fails any scenario that would otherwise skip because the cluster cannot
# exercise it.
: "${E2E_STRICT:=0}"
