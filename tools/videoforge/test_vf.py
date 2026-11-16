"""Regression tests for the vf word/token handling.

Run with `make test` (the Go suite plus this file).

The bug these exist for: whisper.cpp interleaves control tokens with real
words, including a timestamp token at every segment boundary. Those were
merged into the last word of each segment and burned into the rendered
captions, so a Russian short displayed "длиннее[_TT_1328]".
"""
from __future__ import annotations

import importlib.util
import pathlib
import unittest

VF_PATH = pathlib.Path(__file__).resolve().parent / "vf"

spec = importlib.util.spec_from_loader("vf", importlib.machinery.SourceFileLoader("vf", str(VF_PATH)))
vf = importlib.util.module_from_spec(spec)
spec.loader.exec_module(vf)


def token(text: str, start_ms: int, end_ms: int) -> dict:
    return {"text": text, "offsets": {"from": start_ms, "to": end_ms}}


def whisper_json(*segments: list[dict]) -> dict:
    return {
        "transcription": [
            {
                "text": "".join(t["text"] for t in toks),
                "offsets": {"from": toks[0]["offsets"]["from"], "to": toks[-1]["offsets"]["to"]},
                "tokens": toks,
            }
            for toks in segments
        ]
    }


class StripSpecialsTest(unittest.TestCase):
    def test_removes_timestamp_tokens_with_digits(self):
        # The exact shape from the reported bug.
        self.assertEqual(vf.strip_specials("длиннее[_TT_1328]"), "длиннее")
        self.assertEqual(vf.strip_specials("решал[_TT_376]"), "решал")

    def test_removes_boundary_and_language_tokens(self):
        self.assertEqual(vf.strip_specials("[_BEG_]"), "")
        self.assertEqual(vf.strip_specials("<|startoftranscript|>"), "")
        self.assertEqual(vf.strip_specials("<|ru|>привет"), "привет")

    def test_leaves_ordinary_brackets_alone(self):
        self.assertEqual(vf.strip_specials("see [1] and [note]"), "see [1] and [note]")
        self.assertEqual(vf.strip_specials("no tokens here"), "no tokens here")


class WordsFromWhisperTest(unittest.TestCase):
    def test_timestamp_token_at_segment_end_is_not_glued_to_a_word(self):
        js = whisper_json(
            [
                token(" длин", 26000, 26200),
                token("нее", 26200, 26560),
                token("[_TT_1328]", 26560, 26560),
            ]
        )
        words = vf.words_from_whisper(js)
        self.assertEqual([w["text"] for w in words], ["длиннее"])
        self.assertFalse(any("[_TT" in w["text"] for w in words))

    def test_boundary_token_at_segment_start_is_dropped(self):
        js = whisper_json(
            [
                token("[_BEG_]", 0, 0),
                token(" Привет", 0, 400),
            ]
        )
        self.assertEqual([w["text"] for w in vf.words_from_whisper(js)], ["Привет"])

    def test_multi_segment_transcript_stays_clean(self):
        js = whisper_json(
            [token(" один", 0, 500), token("[_TT_50]", 500, 500)],
            [token(" два", 500, 900), token("[_TT_90]", 900, 900)],
        )
        words = vf.words_from_whisper(js)
        self.assertEqual([w["text"] for w in words], ["один", "два"])

    def test_sub_word_pieces_are_merged(self):
        js = whisper_json(
            [
                token(" прав", 0, 200),
                token("иль", 200, 400),
                token("ном", 400, 600),
            ]
        )
        self.assertEqual([w["text"] for w in vf.words_from_whisper(js)], ["правильном"])

    def test_word_timings_stay_monotonic(self):
        js = whisper_json(
            [token(" а", 0, 300), token(" б", 250, 500), token("[_TT_50]", 500, 500)]
        )
        words = vf.words_from_whisper(js)
        previous = -1.0
        for word in words:
            self.assertGreaterEqual(word["start"], previous)
            self.assertGreater(word["end"], word["start"])
            previous = word["start"]


if __name__ == "__main__":
    unittest.main()
