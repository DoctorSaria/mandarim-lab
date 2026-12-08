#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
APP_DIR="${ROOT_DIR}/apps/game-translator"
VENV_DIR="${APP_DIR}/.venv"

echo "[game-hud-setup] Criando virtualenv isolada em ${VENV_DIR}..."
python3 -m venv "${VENV_DIR}"
"${VENV_DIR}/bin/pip" install --upgrade pip
"${VENV_DIR}/bin/pip" install -r "${APP_DIR}/requirements.txt"
# TransformersConverter requer torch para converter pesos HuggingFace (CPU wheel leve; inferência usa CTranslate2 CUDA/CPU)
"${VENV_DIR}/bin/pip" install --index-url https://download.pytorch.org/whl/cpu torch

MODEL="${1:-opus-mt-zh-en}"
echo "[game-hud-setup] Baixando/convertendo modelo CTranslate2 (${MODEL}) em data/models/..."
"${VENV_DIR}/bin/python" "${APP_DIR}/sidecar/download_models.py" --model "${MODEL}" --models-dir "${ROOT_DIR}/data/models"

echo ""
echo "[game-hud-setup] Pronto! Para baixar também o modelo multilíngue (PT/EN/ZH ~600MB), rode:"
echo "  ${VENV_DIR}/bin/python ${APP_DIR}/sidecar/download_models.py --model nllb-600m --models-dir ${ROOT_DIR}/data/models"
