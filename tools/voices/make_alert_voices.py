"""Make the recorded voices of alert rows with Piper (voice-alerts.md step 1).

For each row of web/settings/alertsMapping.json whose Sound is its own Id (en-US) or its
Id + "_IT" (it-IT), it speaks the row's "Say" field if it has one, else its "Text", and
writes <Sound>.wav (16 bit mono 48 kHz) and <Sound>.mp3 (64 kbps mono 48 kHz) to
web/RB-01/sounds/. Leading and trailing silence is trimmed, and the loudness is brought to
that of the terrain voices (-14 LUFS, peak -1.5 dBFS).

A recording made by hand replaces the file with the same name: run with --missing so that
only rows with no file are spoken, and recorded files are kept.

Usage:
  python3 -I tools/voices/make_alert_voices.py --check            list rows that have no file
  python3 -I tools/voices/make_alert_voices.py --only EVENT_TYPE_RALT_ \\
      --piper /opt/addons/rbvoice/bin/piper \\
      --model en-US=/path/en_GB-alan-medium.onnx --model it-IT=/path/it_IT-paola-medium.onnx
Options: --missing (keep existing files), --length-scale 0.85 (faster speech)
Needs ffmpeg. --check needs nothing but Python, so CI can run it.
"""
import argparse
import json
import os
import subprocess
import sys
import tempfile

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
MAPPING = os.path.join(ROOT, "web", "settings", "alertsMapping.json")
SOUNDS = os.path.join(ROOT, "web", "RB-01", "sounds")
SUFFIX = {"en-US": "", "it-IT": "_IT"}

# Trim the silence at both ends, then the loudness of the existing voices
FILTER = ("silenceremove=start_periods=1:start_threshold=-45dB:start_silence=0.01,"
          "areverse,silenceremove=start_periods=1:start_threshold=-45dB:start_silence=0.03,areverse,"
          "loudnorm=I=-14:TP=-1.5:LRA=7")


def voiced_rows(only):
    """(language, row) of every row whose sound is its own voice, filtered by Id prefix."""
    with open(MAPPING, encoding="utf-8") as f:
        mapping = json.load(f)
    for lang, rows in mapping.items():
        suffix = SUFFIX.get(lang)
        if suffix is None:
            continue
        for row in rows:
            if row.get("Sound") != row.get("Id", "") + suffix:
                continue
            if only and not row["Id"].startswith(only):
                continue
            yield lang, row


def missing(sound):
    return [ext for ext in (".wav", ".mp3") if not os.path.exists(os.path.join(SOUNDS, sound + ext))]


def duration(path):
    out = subprocess.run(["ffprobe", "-v", "error", "-show_entries", "format=duration",
                          "-of", "default=nw=1:nk=1", path], capture_output=True, text=True, check=True)
    return float(out.stdout.strip())


def speak(piper, model, text, sound, length_scale):
    with tempfile.TemporaryDirectory() as tmp:
        raw = os.path.join(tmp, "raw.wav")
        subprocess.run([piper, "-m", model, "-f", raw, "--length-scale", str(length_scale),
                        "--sentence-silence", "0"], input=text, text=True, check=True,
                       capture_output=True)
        wav = os.path.join(SOUNDS, sound + ".wav")
        mp3 = os.path.join(SOUNDS, sound + ".mp3")
        subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", raw, "-af", FILTER, "-ar", "48000", "-ac", "1",
                        "-c:a", "pcm_s16le", wav], check=True)
        subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", wav, "-ar", "48000", "-ac", "1",
                        "-c:a", "libmp3lame", "-b:a", "64k", mp3], check=True)
    return duration(wav)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--check", action="store_true")
    ap.add_argument("--only", default="")
    ap.add_argument("--missing", action="store_true")
    ap.add_argument("--piper", default="piper")
    ap.add_argument("--model", action="append", default=[], help="LANG=path.onnx")
    ap.add_argument("--length-scale", type=float, default=1.0)
    args = ap.parse_args()

    if args.check:
        bad = [(lang, row["Sound"], missing(row["Sound"])) for lang, row in voiced_rows(args.only)
               if missing(row["Sound"])]
        for lang, sound, exts in bad:
            print(f"{lang} {sound}: no {' '.join(exts)}")
        return 1 if bad else 0

    models = dict(m.split("=", 1) for m in args.model)
    for lang, row in voiced_rows(args.only):
        if args.missing and not missing(row["Sound"]):
            continue
        if lang not in models:
            print(f"{lang} {row['Sound']}: no --model for {lang}, skipped", file=sys.stderr)
            continue
        text = row.get("Say") or row["Text"]
        seconds = speak(args.piper, models[lang], text, row["Sound"], args.length_scale)
        print(f"{lang} {row['Sound']}: \"{text}\" {seconds:.2f} s")
    return 0


if __name__ == "__main__":
    sys.exit(main())
