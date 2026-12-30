#!/bin/bash
# Raises the major version by 1 in mygo.json and mygo.appstore.json, which
# must agree: App Store Connect takes each version once. Run by `task deploy`
# after a successful upload, so the files hold the next version to ship.

set -e
cd "$(dirname "$0")/.."

current=$(sed -n 's/.*"version": "\([0-9]*\)\.\([0-9]*\)\.\([0-9]*\)".*/\1/p' mygo.appstore.json)
rest=$(sed -n 's/.*"version": "[0-9]*\.\([0-9]*\.[0-9]*\)".*/\1/p' mygo.appstore.json)
if [ -z "$current" ] || [ -z "$rest" ]; then
    echo "Error: no X.Y.Z version in mygo.appstore.json" >&2
    exit 1
fi
old="$current.$rest"
new="$((current + 1)).$rest"

for f in mygo.json mygo.appstore.json; do
    sed -i '' "s/\"version\": \"$old\"/\"version\": \"$new\"/" "$f"
done
echo "Version $old -> $new"
