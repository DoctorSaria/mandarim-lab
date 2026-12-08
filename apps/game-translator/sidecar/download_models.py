#!/usr/bin/env python3
"""Downloads and quantizes translation models into CTranslate2 format under data/models/."""

from __future__ import annotations

import argparse
from pathlib import Path


MODELS = {
    "opus-mt-zh-en": {
        "hf_id": "Helsinki-NLP/opus-mt-zh-en",
        "dir": "opus-mt-zh-en",
        "desc": "Leve (~150MB INT8) · Chinês -> Inglês",
    },
    "nllb-600m": {
        "hf_id": "facebook/nllb-200-distilled-600M",
        "dir": "nllb-200-distilled-600M",
        "desc": "Multilíngue (~600MB INT8) · Chinês <-> Inglês / Português",
    },
}


def main() -> None:
    parser = argparse.ArgumentParser(description="Baixar e converter modelos CTranslate2 para data/models/")
    parser.add_argument(
        "--model",
        choices=list(MODELS.keys()),
        default="opus-mt-zh-en",
        help="Modelo a baixar (padrão: opus-mt-zh-en para Inglês leve)",
    )
    parser.add_argument("--models-dir", default="data/models")
    parser.add_argument("--quantization", default="int8", choices=["int8", "int8_float16", "float16", "float32"])
    args = parser.parse_args()

    spec = MODELS[args.model]
    out_dir = Path(args.models_dir).resolve() / spec["dir"]
    if (out_dir / "model.bin").exists():
        print(f"[download_models] Modelo '{args.model}' já existe em {out_dir}")
        return

    out_dir.mkdir(parents=True, exist_ok=True)
    print(f"[download_models] Baixando e convertendo {spec['hf_id']} ({spec['desc']}) -> {out_dir}...")

    import ctranslate2  # type: ignore
    from transformers import AutoTokenizer  # type: ignore

    converter = ctranslate2.converters.TransformersConverter(spec["hf_id"])
    converter.convert(str(out_dir), quantization=args.quantization, force=True)

    tokenizer = AutoTokenizer.from_pretrained(spec["hf_id"])
    tokenizer.save_pretrained(str(out_dir))
    print(f"[download_models] Concluído: {out_dir}")


if __name__ == "__main__":
    main()
