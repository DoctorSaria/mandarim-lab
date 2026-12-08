#!/usr/bin/env python3
"""Isolated local HTTP sidecar for RapidOCR + CTranslate2 (Mandarim Lab Game Translator)."""

from __future__ import annotations

import argparse
import ctypes
import io
import json
import os
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any


NLLB_LANG_CODES = {
    "zh": "zho_Hans",
    "en": "eng_Latn",
    "pt": "por_Latn",
}

MODEL_DIRS = {
    "opus-mt-zh-en": "opus-mt-zh-en",
    "nllb-600m": "nllb-200-distilled-600M",
}


class SidecarRuntime:
    def __init__(self, models_dir: Path) -> None:
        self.models_dir = models_dir
        self._ocr_lock = threading.Lock()
        self._ocr_engine: Any = None
        self._ocr_err: str = ""

        self._tr_lock = threading.Lock()
        self._translators: dict[str, tuple[Any, Any, str]] = {}

    def _ensure_cublas12(self) -> bool:
        try:
            ctypes.CDLL("libcublas.so.12")
            return True
        except OSError:
            pass
        for base in ("/usr/local/lib/ollama/cuda_v12", "/usr/local/cuda-12/lib64", "/usr/local/cuda/lib64"):
            lt_path = Path(base) / "libcublasLt.so.12"
            cb_path = Path(base) / "libcublas.so.12"
            if lt_path.exists() and cb_path.exists():
                try:
                    ctypes.CDLL(str(lt_path), mode=ctypes.RTLD_GLOBAL)
                    ctypes.CDLL(str(cb_path), mode=ctypes.RTLD_GLOBAL)
                    return True
                except OSError:
                    continue
        return False

    def detect_device(self) -> str:
        try:
            import ctranslate2  # type: ignore

            if ctranslate2.get_cuda_device_count() > 0 and self._ensure_cublas12():
                return "cuda"
        except Exception:
            pass
        return "cpu"

    def available_models(self) -> list[str]:
        found: list[str] = []
        if not self.models_dir.exists():
            return found
        for key, subdir in MODEL_DIRS.items():
            p = self.models_dir / subdir
            if (p / "model.bin").exists():
                found.append(key)
        return found

    def get_ocr(self) -> Any:
        with self._ocr_lock:
            if self._ocr_engine is not None:
                return self._ocr_engine
            try:
                try:
                    from rapidocr import RapidOCR  # type: ignore
                except ImportError:
                    from rapidocr_onnxruntime import RapidOCR  # type: ignore

                self._ocr_engine = RapidOCR()
                self._ocr_err = ""
                return self._ocr_engine
            except Exception as exc:
                self._ocr_err = f"RapidOCR indisponível: {exc}"
                raise RuntimeError(self._ocr_err) from exc

    @staticmethod
    def _poly_to_rect(poly: Any, img_w: int, img_h: int) -> tuple[int, int, int, int]:
        if poly is None or img_w <= 0 or img_h <= 0:
            return 0, 0, 0, 0
        try:
            pts = poly.tolist() if hasattr(poly, "tolist") else list(poly)
            xs = [float(pt[0]) for pt in pts if len(pt) >= 2]
            ys = [float(pt[1]) for pt in pts if len(pt) >= 2]
            if not xs or not ys:
                return 0, 0, 0, 0
            x0 = max(0, min(img_w - 1, int(round(min(xs)))))
            y0 = max(0, min(img_h - 1, int(round(min(ys)))))
            x1 = max(x0, min(img_w, int(round(max(xs)))))
            y1 = max(y0, min(img_h, int(round(max(ys)))))
            return x0, y0, max(0, x1 - x0), max(0, y1 - y0)
        except Exception:
            return 0, 0, 0, 0

    def ocr_png(self, png_bytes: bytes) -> dict[str, Any]:
        import numpy as np  # type: ignore
        from PIL import Image  # type: ignore

        ocr = self.get_ocr()
        img = Image.open(io.BytesIO(png_bytes)).convert("RGB")
        img_w, img_h = img.size
        arr = np.array(img)
        raw = ocr(arr)
        if not raw:
            return {"text": "", "lines": [], "confidence": 0.0, "image_width": img_w, "image_height": img_h, "blocks": []}

        lines: list[str] = []
        confs: list[float] = []
        blocks: list[dict[str, Any]] = []

        # RapidOCR 2.x/3.x retorna RapidOCROutput (atributos txts/scores/boxes)
        if hasattr(raw, "txts"):
            txts = getattr(raw, "txts", None) or ()
            scores = getattr(raw, "scores", None) or ()
            boxes = getattr(raw, "boxes", None)
            if boxes is None:
                boxes = ()
            for i, txt in enumerate(txts):
                s = str(txt).strip()
                if not s:
                    continue
                lines.append(s)
                conf = 0.0
                if i < len(scores):
                    try:
                        conf = float(scores[i])
                        confs.append(conf)
                    except Exception:
                        pass
                poly = boxes[i] if i < len(boxes) else None
                bx, by, bw, bh = self._poly_to_rect(poly, img_w, img_h)
                if bw > 0 and bh > 0:
                    blocks.append({
                        "text": s,
                        "x": bx,
                        "y": by,
                        "w": bw,
                        "h": bh,
                        "confidence": round(conf, 4),
                    })
        else:
            # Compatibilidade com rapidocr-onnxruntime legado: (lista_itens, elapsed)
            items = raw[0] if isinstance(raw, tuple) else raw
            for item in items or ():
                if len(item) >= 3 and str(item[1]).strip():
                    s = str(item[1]).strip()
                    lines.append(s)
                    conf = 0.0
                    try:
                        conf = float(item[2])
                        confs.append(conf)
                    except Exception:
                        pass
                    bx, by, bw, bh = self._poly_to_rect(item[0], img_w, img_h)
                    if bw > 0 and bh > 0:
                        blocks.append({
                            "text": s,
                            "x": bx,
                            "y": by,
                            "w": bw,
                            "h": bh,
                            "confidence": round(conf, 4),
                        })

        avg_conf = sum(confs) / len(confs) if confs else 0.0
        return {
            "text": " ".join(lines).strip(),
            "lines": lines,
            "confidence": round(avg_conf, 4),
            "image_width": img_w,
            "image_height": img_h,
            "blocks": blocks,
        }

    def pick_model_key(self, requested: str, from_lang: str, to_lang: str) -> str:
        avail = self.available_models()
        req = (requested or "").strip()
        if req in avail:
            if req == "opus-mt-zh-en" and from_lang == "zh" and to_lang == "en":
                return req
            if req != "opus-mt-zh-en":
                return req
        if from_lang == "zh" and to_lang == "en" and "opus-mt-zh-en" in avail:
            return "opus-mt-zh-en"
        if "nllb-600m" in avail:
            return "nllb-600m"
        if avail:
            return avail[0]
        return req or "opus-mt-zh-en"

    def get_translator(self, model_key: str, force_cpu: bool = False) -> tuple[Any, Any, str]:
        with self._tr_lock:
            if not force_cpu and model_key in self._translators:
                return self._translators[model_key]

            subdir = MODEL_DIRS.get(model_key, model_key)
            model_path = self.models_dir / subdir
            if not (model_path / "model.bin").exists():
                raise RuntimeError(
                    f"Modelo '{model_key}' não baixado em {model_path}. "
                    f"Rode: ./apps/game-translator/.venv/bin/python apps/game-translator/sidecar/download_models.py --model {model_key}"
                )

            import ctranslate2  # type: ignore
            from transformers import AutoTokenizer  # type: ignore

            device = "cpu" if force_cpu else self.detect_device()
            compute = "int8_float16" if device == "cuda" else "int8"
            try:
                tr = ctranslate2.Translator(str(model_path), device=device, compute_type=compute)
            except Exception:
                device = "cpu"
                tr = ctranslate2.Translator(str(model_path), device="cpu", compute_type="int8")

            tok = AutoTokenizer.from_pretrained(str(model_path), local_files_only=True)
            self._translators[model_key] = (tr, tok, device)
            return tr, tok, device

    def _run_translate_batch(self, tr: Any, tok: Any, text: str, from_lang: str, to_lang: str, model_key: str) -> str:
        if model_key == "nllb-600m":
            src_code = NLLB_LANG_CODES.get(from_lang, "zho_Hans")
            tgt_code = NLLB_LANG_CODES.get(to_lang, "eng_Latn")
            tok.src_lang = src_code
            encoded = tok.encode(text)
            tokens = tok.convert_ids_to_tokens(encoded)
            results = tr.translate_batch([tokens], target_prefix=[[tgt_code]], beam_size=2, max_decoding_length=160)
            out_tokens = results[0].hypotheses[0]
            if out_tokens and out_tokens[0] == tgt_code:
                out_tokens = out_tokens[1:]
            out_ids = tok.convert_tokens_to_ids(out_tokens)
            return tok.decode(out_ids, skip_special_tokens=True).strip()

        encoded = tok.encode(text)
        tokens = tok.convert_ids_to_tokens(encoded)
        results = tr.translate_batch([tokens], beam_size=2, max_decoding_length=160)
        out_tokens = results[0].hypotheses[0]
        out_ids = tok.convert_tokens_to_ids(out_tokens)
        return tok.decode(out_ids, skip_special_tokens=True).strip()

    def translate(self, text: str, from_lang: str, to_lang: str, requested_model: str) -> dict[str, Any]:
        model_key = self.pick_model_key(requested_model, from_lang, to_lang)
        if model_key == "opus-mt-zh-en" and not (from_lang == "zh" and to_lang == "en"):
            raise RuntimeError(
                f"Direção {from_lang}->{to_lang} requer o modelo multilíngue 'nllb-600m'. "
                "Baixe com: download_models.py --model nllb-600m"
            )

        tr, tok, device = self.get_translator(model_key)
        try:
            translated = self._run_translate_batch(tr, tok, text, from_lang, to_lang, model_key)
        except Exception as exc:
            if device == "cuda":
                tr, tok, device = self.get_translator(model_key, force_cpu=True)
                translated = self._run_translate_batch(tr, tok, text, from_lang, to_lang, model_key)
            else:
                raise exc

        return {
            "target_text": translated,
            "model": model_key,
            "device": device,
        }

    def warmup_ocr_async(self) -> None:
        try:
            self.get_ocr()
        except Exception:
            pass

    def health(self) -> dict[str, Any]:
        ocr_ok = False
        ocr_msg = ""
        try:
            try:
                import rapidocr  # noqa: F401
            except ImportError:
                import rapidocr_onnxruntime  # noqa: F401
            ocr_ok = True
            ocr_msg = "RapidOCR pronto"
        except Exception as exc:
            ocr_msg = f"RapidOCR ausente: {exc}"

        avail = self.available_models()
        tr_ok = False
        tr_msg = ""
        try:
            import ctranslate2  # noqa: F401
            if avail:
                tr_ok = True
                tr_msg = f"Modelos disponíveis: {', '.join(avail)}"
            else:
                tr_msg = f"Nenhum modelo convertido em {self.models_dir} (rode download_models.py)"
        except Exception as exc:
            tr_msg = f"CTranslate2 ausente: {exc}"

        return {
            "ok": ocr_ok or tr_ok,
            "ocr_available": ocr_ok,
            "ocr_message": ocr_msg,
            "translator_available": tr_ok,
            "translator_model": avail[0] if avail else "",
            "available_models": avail,
            "device": self.detect_device(),
            "translator_message": tr_msg,
        }


def make_handler(runtime: SidecarRuntime) -> type[BaseHTTPRequestHandler]:
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt: str, *args: Any) -> None:
            return

        def _send_json(self, code: int, payload: dict[str, Any]) -> None:
            raw = json.dumps(payload, ensure_ascii=False).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

        def do_GET(self) -> None:  # noqa: N802
            if self.path == "/health":
                self._send_json(200, runtime.health())
                return
            self._send_json(404, {"error": "not found"})

        def do_POST(self) -> None:  # noqa: N802
            length = int(self.headers.get("Content-Length", "0") or 0)
            body = self.rfile.read(min(length, 16 * 1024 * 1024)) if length > 0 else b""

            if self.path == "/ocr":
                try:
                    self._send_json(200, runtime.ocr_png(body))
                except Exception as exc:
                    self._send_json(500, {"error": str(exc)})
                return

            if self.path == "/translate":
                try:
                    req = json.loads(body.decode("utf-8") or "{}")
                    text = str(req.get("text", "")).strip()
                    if not text:
                        self._send_json(400, {"error": "text obrigatório"})
                        return
                    from_lang = str(req.get("from_lang", "zh")).strip() or "zh"
                    to_lang = str(req.get("to_lang", "en")).strip() or "en"
                    model = str(req.get("model", "")).strip()
                    self._send_json(200, runtime.translate(text, from_lang, to_lang, model))
                except Exception as exc:
                    self._send_json(500, {"error": str(exc)})
                return

            self._send_json(404, {"error": "not found"})

    return Handler


def main() -> None:
    parser = argparse.ArgumentParser(description="Mandarim Lab Local OCR + CTranslate2 Sidecar")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=int(os.getenv("MLAB_SIDECAR_PORT", "18766")))
    parser.add_argument("--models-dir", default="data/models")
    args = parser.parse_args()

    runtime = SidecarRuntime(Path(args.models_dir).resolve())
    threading.Thread(target=runtime.warmup_ocr_async, daemon=True).start()
    server = ThreadingHTTPServer((args.host, args.port), make_handler(runtime))
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
