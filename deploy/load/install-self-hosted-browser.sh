#!/usr/bin/env bash
# Ubuntu-only disposable CI guest. The hosted runner retains Playwright's own
# --with-deps path. Do not broaden sudo to sh: install the exact package list
# for Chromium in pinned playwright-core 1.65.2, then run its real installer.
set -euo pipefail
[[ "${RUNNER_ENVIRONMENT:-}" == self-hosted && "${RUNNER_OS:-}" == Linux ]]
. /etc/os-release
[[ "$ID" == ubuntu && "$VERSION_ID" == 24.04 ]]
node -e 'if(require("./deploy/load/node_modules/playwright-core/package.json").version!=="1.65.2")throw Error("Review Linux Chromium dependencies for changed Playwright version")'
packages=(
  xvfb fonts-noto-color-emoji fonts-unifont libfontconfig1 libfreetype6
  xfonts-cyrillic xfonts-scalable fonts-liberation fonts-ipafont-gothic
  fonts-wqy-zenhei fonts-tlwg-loma-otf fonts-freefont-ttf
  libasound2t64 libatk-bridge2.0-0t64 libatk1.0-0t64 libatspi2.0-0t64
  libcairo2 libcups2t64 libdbus-1-3 libdrm2 libgbm1 libglib2.0-0t64
  libnspr4 libnss3 libpango-1.0-0 libx11-6 libxcb1 libxcomposite1
  libxdamage1 libxext6 libxfixes3 libxkbcommon0 libxrandr2
)
missing=()
for package in "${packages[@]}"; do
  status=$(dpkg-query -W -f='${db:Status-Abbrev}' "$package" 2>/dev/null || true)
  [[ "$status" == ii* ]] || missing+=("$package")
done
if (("${#missing[@]}")); then
  sudo -n apt-get update -qq
  sudo -n apt-get install -y --no-install-recommends "${missing[@]}"
fi
npm exec --prefix deploy/load -- playwright-core install chromium
