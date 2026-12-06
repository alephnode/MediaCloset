#!/bin/sh
#
# set-build-number.sh
# Run by the "Set build number" build phase. Writes the git commit count into
# CFBundleVersion of the built Info.plist, so every archive gets a higher build
# number without editing the project. The source Info.plist is never changed.
#
# Falls back to CURRENT_PROJECT_VERSION (already in the plist) when git or the
# full history is unavailable, for example in a shallow CI checkout.

set -u

plist="${TARGET_BUILD_DIR}/${INFOPLIST_PATH}"
stamp="${DERIVED_FILE_DIR}/build-number.stamp"

level=note
[ "${CONFIGURATION:-}" = "Release" ] && level=warning

count=""
if command -v git >/dev/null 2>&1 \
    && [ "$(git -C "$SRCROOT" rev-parse --is-shallow-repository 2>/dev/null)" = "false" ]; then
    count=$(git -C "$SRCROOT" rev-list --count HEAD 2>/dev/null) || count=""
fi

case "$count" in
    '' | *[!0-9]*)
        echo "$level: git history unavailable; keeping build number ${CURRENT_PROJECT_VERSION:-unset}"
        ;;
    *)
        # PlistBuddy can exit 0 even when it cannot write, so read the value back.
        /usr/libexec/PlistBuddy -c "Set :CFBundleVersion $count" "$plist"
        if [ "$(/usr/libexec/PlistBuddy -c "Print :CFBundleVersion" "$plist" 2>/dev/null)" != "$count" ]; then
            echo "error: could not set CFBundleVersion to $count in $plist"
            exit 1
        fi
        echo "Build number set to $count"
        ;;
esac

mkdir -p "$DERIVED_FILE_DIR" && touch "$stamp"
