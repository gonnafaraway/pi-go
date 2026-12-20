package env

import "strings"

// The outer shell expands the trusted installation path. The login shell
// receives it in $0 and forwards the protocol arguments without re-parsing.
func loginCommand(quotedPath string) string {
	return `exec "$SHELL" -lc 'exec "$0" "$@"' ` + quotedPath
}

const posixHash = `hash() {
 if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "$1" | cut -d' ' -f1
 elif command -v shasum >/dev/null 2>&1; then
  shasum -a 256 "$1" | cut -d' ' -f1
 elif command -v openssl >/dev/null 2>&1; then
  openssl dgst -sha256 "$1" | sed 's/.*= //'
 else
  echo none
 fi
}
`

const checkDaemon = `if [ -f "$f" ] && [ -x "$f" ] && [ ! -L "$f" ] && [ "$(hash "$f")" = "$digest" ]; then
 echo present
elif [ "$(hash /dev/null)" = none ]; then
 echo nohash
else
 echo missing
fi`

// The temporary file lives on the destination filesystem. A failed transfer
// never replaces the running daemon or deletes another version.
const installDaemon = `umask 077
d=$(dirname "$f")
mkdir -p "$d"
[ ! -L "$d" ] && [ ! -d "$f" ] || exit 1
t=$(mktemp "$d/.pi-env-XXXXXXXX")
trap 'rm -f "$t"' EXIT
cat > "$t"
if [ "$(hash "$t")" != "$digest" ]; then
 echo "pi-env upload is corrupt" >&2
 exit 1
fi
chmod 700 "$t"
mv -f "$t" "$f"
echo deployed`

func deploymentScripts(remote, digest string) (string, string) {
	preface := "set -eu\n" + posixHash + "f=" + remote + "\ndigest=" + digest + "\n"
	command := func(body string) string {
		return "sh -c '" + strings.ReplaceAll(preface+body, "'", "'\\''") + "'"
	}
	return command(checkDaemon), command(installDaemon)
}
