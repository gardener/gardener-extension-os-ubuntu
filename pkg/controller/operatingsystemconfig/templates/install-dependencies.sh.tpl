UBUNTU_VERSION=""
BUILD_SERIAL=""
if [ -f /etc/os-release ]; then
  UBUNTU_VERSION=$(grep '^VERSION_ID=' /etc/os-release | cut -d= -f2 | tr -d '"')
fi
if [ -f /etc/cloud/build.info ]; then
  BUILD_SERIAL=$(grep '^serial:' /etc/cloud/build.info | awk '{print $2}')
fi

until apt-get update -qq; do
  _retry=$(( ${_retry:-0} + 1 ))
  [ "$_retry" -ge 10 ] && { echo "ERROR: apt-get update failed after $_retry attempts" >&2; exit 1; }
  sleep 5
done

install_package() {
  local name=$1
  local version=$2
  local hold=$3

  if [ -n "$version" ]; then
    # --allow-downgrades: install pinned version even if a newer one is present
    # (--no-upgrade would silently skip and then hold the wrong version).
    until apt-get install --allow-downgrades -qqy "${name}=${version}"; do sleep 1; done
    local installed
    installed=$(dpkg-query -W -f='${Version}' "${name}" 2>/dev/null || true)
    if [ "${installed}" != "${version}" ]; then
      echo "ERROR: package ${name} version mismatch: requested=${version} installed=${installed}" >&2
      exit 1
    fi
  else
    until apt-get install --no-upgrade -qqy "${name}"; do sleep 1; done
  fi

  if [ "$hold" = "true" ]; then
    apt-mark hold "$name"
  fi
}

{{ range . -}}
{{ $name := .Name -}}
{{ if .Blocks -}}
{{ range $idx, $block := .Blocks -}}
{{ if eq $idx 0 -}}
if [[ {{ $block.Condition }} ]]; then
{{- else }}
elif [[ {{ $block.Condition }} ]]; then
{{- end }}
  install_package "{{ $name }}" "{{ $block.Command.Version }}" {{ $block.Command.Hold }}
{{- end }}
{{- if .Fallback }}
else
  install_package "{{ $name }}" "{{ .Fallback.Version }}" {{ .Fallback.Hold }}
fi
{{- else }}
else
  echo "No matching pinned dependency for {{ $name }} (UBUNTU_VERSION=$UBUNTU_VERSION, BUILD_SERIAL=$BUILD_SERIAL)" >&2
fi
{{- end }}
{{ else -}}
install_package "{{ $name }}" "{{ if .Fallback }}{{ .Fallback.Version }}{{ end }}" {{ if .Fallback }}{{ .Fallback.Hold }}{{ else }}false{{ end }}
{{ end -}}
{{ end -}}
