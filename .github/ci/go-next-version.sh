#!/bin/sh
# Reads Go's release list (https://go.dev/dl/?mode=json&include=all) and
# prints the newest release candidate or beta of a Go version that has no
# stable release yet, such as go1.28rc1 while go1.27.x is the latest stable.
# Prints nothing when there is none.
set -eu
jq -r '
  def minor: capture("^go1\\.(?<m>[0-9]+)").m | tonumber;
  ([.[] | select(.stable)][0].version | minor) as $stable
  | [.[] | select(.stable | not) | .version | select(minor > $stable)][0] // empty
'
