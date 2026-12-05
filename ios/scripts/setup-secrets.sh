#!/bin/bash
#
# setup-secrets.sh
# Creates the gitignored secrets files from their committed examples.
# Run from ios/. See SECRETS_SETUP.md.

set -euo pipefail

if [ ! -f "MediaCloset.xcodeproj/project.pbxproj" ]; then
    echo "❌ Run this script from the ios/ directory"
    exit 1
fi

for name in Local Production; do
    target="Configs/${name}.secrets.xcconfig"
    example="${target}.example"
    if [ -f "$target" ]; then
        echo "✅ $target already exists (left unchanged)"
    else
        cp "$example" "$target"
        echo "📝 Created $target from example; edit it with real values"
    fi
done

echo ""
echo "Next:"
echo "  • Local.secrets.xcconfig:      endpoint + API key for Debug builds (Xcode Run)"
echo "  • Production.secrets.xcconfig: endpoint + API key for Release builds (Archive)"
echo "  • Write URLs as https:/\$()/host/query; \"//\" starts a comment in xcconfig files"
