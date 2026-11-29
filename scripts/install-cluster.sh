#!/bin/sh
# mae cluster (paid) edition installer. Served signed-URL-only at
# https://get.mae-cli.com/cluster/install.sh
#
# Same installer as the free edition, with MAE_EDITION=cluster: it downloads
# from the private /cluster/ prefix and cosign-verifies against the
# mae-cli/mae-cluster signing identity. Installs the full `mae` binary
# (core + `mae cluster ...`) to the same location as the free edition.
set -eu
export MAE_EDITION=cluster
exec sh -c 'curl -fsSL https://get.mae-cli.com | sh' "$@"
