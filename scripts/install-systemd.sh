#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

SYSTEMD_USER_DIR="${HOME}/.config/systemd/user"
LOCAL_BIN_DIR="${HOME}/.local/bin"

API_BIN="${REPO_DIR}/bin/api"
SIDECAR_PY="${REPO_DIR}/apps/game-translator/.venv/bin/python"
SIDECAR_SCRIPT="${REPO_DIR}/apps/game-translator/sidecar/worker.py"
MODELS_DIR="${REPO_DIR}/data/models"

if [[ ! -x "${API_BIN}" ]]; then
  echo "Binário não encontrado em ${API_BIN}. Rode 'make build' antes." >&2
  exit 1
fi

mkdir -p "${SYSTEMD_USER_DIR}" "${LOCAL_BIN_DIR}"

# 1. Serviço Leve: API Go + Web SRS + Extensão (sem OCR/CT2 pesado em RAM)
cat > "${SYSTEMD_USER_DIR}/mandarim-api.service" <<EOF
[Unit]
Description=Mandarim Lab API Go (Local-First + Web SRS + Extensão)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${REPO_DIR}
Environment="PORT=18760"
ExecStart="${API_BIN}"
Restart=on-failure
RestartSec=3
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=default.target
EOF

# 2. Serviço Pesado Opcional: Sidecar Python (RapidOCR + Tradutor Neural CTranslate2)
SIDECAR_LD_LINE=""
for candidate in \
  "${REPO_DIR}/apps/game-translator/.venv/lib"/python*/site-packages/nvidia/cudnn/lib \
  "${REPO_DIR}/apps/game-translator/.venv/lib"/python*/site-packages/nvidia/cublas/lib
do
  if [[ -d "${candidate}" ]]; then
    if [[ -n "${SIDECAR_LD_LINE}" ]]; then
      SIDECAR_LD_LINE="${SIDECAR_LD_LINE}:${candidate}"
    else
      SIDECAR_LD_LINE="${candidate}"
    fi
  fi
done

{
  echo "[Unit]"
  echo "Description=Mandarim Lab Sidecar IA (RapidOCR + Tradutor CTranslate2)"
  echo "After=mandarim-api.service"
  echo ""
  echo "[Service]"
  echo "Type=simple"
  echo "WorkingDirectory=${REPO_DIR}"
  if [[ -n "${SIDECAR_LD_LINE}" ]]; then
    echo "Environment=\"LD_LIBRARY_PATH=${SIDECAR_LD_LINE}\""
  fi
  echo "ExecStart=\"${SIDECAR_PY}\" \"${SIDECAR_SCRIPT}\" --port 18766 --models-dir \"${MODELS_DIR}\""
  echo "Restart=on-failure"
  echo "RestartSec=3"
  echo "StandardOutput=journal"
  echo "StandardError=journal"
  echo ""
  echo "[Install]"
  echo "WantedBy=default.target"
} > "${SYSTEMD_USER_DIR}/mandarim-sidecar.service"

# 3. Comandos curtos em ~/.local/bin (funcionam em fish, bash, zsh e atalhos desktop)
cat > "${LOCAL_BIN_DIR}/mlab-leve" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
systemctl --user stop mandarim-sidecar.service 2>/dev/null || true
systemctl --user start mandarim-api.service
echo "Mandarim Lab [MODO LEVE]: API Go ativa (http://localhost:18760) · Sidecar IA desligado."
EOF

cat > "${LOCAL_BIN_DIR}/mlab-full" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
systemctl --user start mandarim-api.service mandarim-sidecar.service
echo "Mandarim Lab [MODO COMPLETO]: API Go (18760) + Sidecar OCR/CT2 (18766) ativos."
EOF

cat > "${LOCAL_BIN_DIR}/mlab-off" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
systemctl --user stop mandarim-sidecar.service 2>/dev/null || true
systemctl --user stop mandarim-api.service 2>/dev/null || true
echo "Mandarim Lab [DESLIGADO]: API e Sidecar parados (0% RAM/CPU)."
EOF

cat > "${LOCAL_BIN_DIR}/mlab-status" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
print_unit() {
  local unit="$1"
  local label="$2"
  local state mem enabled
  state="$(systemctl --user is-active "$unit" 2>/dev/null || true)"
  enabled="$(systemctl --user is-enabled "$unit" 2>/dev/null || true)"
  mem="$(systemctl --user show "$unit" -p MemoryCurrent --value 2>/dev/null || true)"
  if [[ "$mem" =~ ^[0-9]+$ ]] && [[ "$mem" -gt 0 ]]; then
    mem="$((mem / 1024 / 1024)) MB"
  else
    mem="0 MB"
  fi
  printf "%-22s estado=%-10s boot=%-10s ram=%s\n" "$label" "$state" "$enabled" "$mem"
}

print_unit "mandarim-api.service" "mandarim-api (18760)"
print_unit "mandarim-sidecar.service" "mandarim-sidecar (18766)"
echo "Web SRS: http://localhost:18760"
EOF

chmod +x "${LOCAL_BIN_DIR}/mlab-leve" "${LOCAL_BIN_DIR}/mlab-full" "${LOCAL_BIN_DIR}/mlab-off" "${LOCAL_BIN_DIR}/mlab-status"

systemctl --user daemon-reload
systemctl --user disable mandarim-sidecar.service 2>/dev/null || true
systemctl --user enable --now mandarim-api.service

echo ""
echo "Instalação concluída!"
"${LOCAL_BIN_DIR}/mlab-status"
