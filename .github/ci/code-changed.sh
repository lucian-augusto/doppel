#!/bin/sh
# Reads changed file paths, one per line, and prints "true" if any of them
# is more than documentation (a Markdown file or LICENSE), else "false".
if grep -vqE '(\.md|^LICENSE)$'; then
	echo true
else
	echo false
fi
