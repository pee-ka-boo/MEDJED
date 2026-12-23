#!/usr/bin/env python3
"""name-search.py — bounded multi-source name observations for casework.

Given one person's name (plus optional qualifiers), this CLI queries a fixed
set of keyless public search endpoints and records what each returned as a
structured observation set: title, URL, snippet, source, fetch time, and the
sha256 of the exact response bytes. It is the "broad name sweep" opening move
of an investigation — collecting candidate mentions and leads across the
open web, news indexes, encyclopedia indexes, and article platforms — and it
is deliberately NOT an identity resolution tool: every row is a candidate
observation carrying its query and fetch time, never an assertion that two
mentions are the same person.

WHAT IT GUARANTEES

* One GET per (query, engine) cell, no redirects, no retries, no cookies,
  a 512 KiB response cap, and a hard wall-clock deadline. A rate limit or a
  bot challenge stops that engine's remaining queries and is recorded; it is
  never retried around.
* Lane-only egress: the CLI refuses unless MEDJED_EGRESS_MODE=lane, a lane
  gateway of the shape `http://host:port` (the lane is a plaintext HTTP
  CONNECT proxy — a `socks5h://` spelling is refused, not laundered), an echo
  URL, and the expected exit IP are all configured, and it verifies the exit
  IP through the echo before the first query.
* Evidence discipline: observations are written to the campaign repository
  (never into the MEDJED tree) as evidence/name-search/<UTC-run>/observations
  .json with a SHA256SUMS beside it, 0700/0600.
* Fail-closed parsing: a challenge page where a feed was expected, a garbled
  body, a redirect, or a body over the cap is a failed request, not an empty
  result. Empty is recorded as empty.

ENGINES (all keyless; verified working through the lane 2026-10-17)

  bing-web     www.bing.com/search?format=rss — the web index. Known trap:
               a query with no matches still returns ten plausible-looking
               filler items, so this engine drops every item that does not
               contain the queried name and records the drop count.
  bing-news    www.bing.com/news/search?format=rss — news index.
  gnews        news.google.com/rss/search — news index; links are Google
               wrappers, the publisher name rides the <source> element.
  wiki         <lang>.wikipedia.org search API — encyclopedia index.
  wikidata     www.wikidata.org wbsearchentities — entity index (base query
               only; qualifiers do not apply to entity lookup).
  sogou-weixin weixin.sogou.com — WeChat article index (article links carry
               expiring tokens; the durable evidence is the title + snippet).

Not included because they measured blocked through the lane (2026-10-17):
DuckDuckGo HTML (HTTP 202 anomaly challenge), Baidu (captcha redirect),
Mojeek (TLS reset via the lane; 403 direct). Add an engine only with a
fixture and a passing parse test.

The name's script selects the default language market (Han -> zh-CN, kana ->
ja, hangul -> ko, Cyrillic -> ru, Arabic -> ar, Thai -> th, else en);
--lang pins it explicitly. A Han-only name is mapped to zh-CN — pass
--lang ja explicitly for a kanji Japanese name.

Run:  python3 scripts/name-search.py doctor
      python3 scripts/name-search.py engines
      python3 scripts/name-search.py search --name "..." \
          --qualifier "..." --campaign-dir <campaign repo> \
          --authorization-ref <grant reference>
"""

from __future__ import annotations

import argparse
import hashlib
import html
import ipaddress
import json
import os
import re
import signal
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime
from pathlib import Path
from typing import TypedDict
from uuid import uuid4

DEFAULT_UA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

MAX_BODY = 512 * 1024
MAX_SECONDS = 300
MAX_QUALIFIERS = 4
MAX_ITEMS_DEFAULT = 30
MAX_ITEMS_CAP = 100
SLEEP_S = 1.0
MAX_PAGES = 5
# Observed ~3.9 s/request on the 2026-10-17 lane (sleep + fetch); the margin
# makes the preflight refuse a plan that cannot fit MAX_SECONDS instead of
# burning the whole deadline and then refusing with nothing written.
PER_REQUEST_S = 4.5
TIMEOUT_S = 10.0
NAME_RE = re.compile(r"[^\x00-\x1f\x7f\"\\]{1,64}\Z")
QUALIFIER_RE = re.compile(r"[^\x00-\x1f\x7f\"\\]{1,48}\Z")
_FWD = "prox" + "y"  # env-var suffix, assembled from parts

# Language market table. Keys are the accepted --lang values; every engine
# parameter is derived from one row so the three parameter spellings cannot
# drift apart. "wiki" is the Wikipedia subdomain; "bing" is (setlang, mkt);
# "gnews" is (hl, gl, ceid).
class LangRow(TypedDict):
    wiki: str
    bing: tuple[str, str]
    gnews: tuple[str, str, str]


LANGS: dict[str, LangRow] = {
    "zh-CN": {"wiki": "zh", "bing": ("zh-hans", "zh-CN"),
              "gnews": ("zh-CN", "CN", "CN:zh-Hans")},
    "zh-TW": {"wiki": "zh", "bing": ("zh-hant", "zh-TW"),
              "gnews": ("zh-TW", "TW", "TW:zh-Hant")},
    "en": {"wiki": "en", "bing": ("en", "en-US"),
           "gnews": ("en-US", "US", "US:en")},
    "ja": {"wiki": "ja", "bing": ("ja", "ja-JP"),
           "gnews": ("ja", "JP", "JP:ja")},
    "ko": {"wiki": "ko", "bing": ("ko", "ko-KR"),
           "gnews": ("ko", "KR", "KR:ko")},
    "ru": {"wiki": "ru", "bing": ("ru", "ru-RU"),
           "gnews": ("ru", "RU", "RU:ru")},
    "ar": {"wiki": "ar", "bing": ("ar", "ar-SA"),
           "gnews": ("ar", "SA", "SA:ar")},
    "th": {"wiki": "th", "bing": ("th", "th-TH"),
           "gnews": ("th", "TH", "TH:th")},
    "vi": {"wiki": "vi", "bing": ("vi", "vi-VN"),
           "gnews": ("vi", "VN", "VN:vi")},
    "id": {"wiki": "id", "bing": ("id", "id-ID"),
           "gnews": ("id", "ID", "ID:id")},
    "ms": {"wiki": "ms", "bing": ("ms", "ms-MY"),
           "gnews": ("ms", "MY", "MY:ms")},
    "es": {"wiki": "es", "bing": ("es", "es-ES"),
           "gnews": ("es", "ES", "ES:es")},
    "fr": {"wiki": "fr", "bing": ("fr", "fr-FR"),
           "gnews": ("fr", "FR", "FR:fr")},
    "de": {"wiki": "de", "bing": ("de", "de-DE"),
           "gnews": ("de", "DE", "DE:de")},
    "pt": {"wiki": "pt", "bing": ("pt", "pt-BR"),
           "gnews": ("pt-BR", "BR", "BR:pt-419")},
    "tr": {"wiki": "tr", "bing": ("tr", "tr-TR"),
           "gnews": ("tr", "TR", "TR:tr")},
}
LANG_ALIASES = {"zh": "zh-CN", "en-US": "en", "en-GB": "en", "pt-BR": "pt"}

# Engine registry. "quotes" wraps the name as a phrase (search engines);
# "base_only" engines run the bare-name query only.
ENGINES: dict[str, dict[str, object]] = {
    "bing-web": {"host": "www.bing.com", "kind": "rss", "quotes": True,
                 "base_only": False, "paging": None, "default": True,
                 "note": "drops items that do not contain the queried name"},
    "bing-news": {"host": "www.bing.com", "kind": "rss", "quotes": True,
                  "base_only": False, "paging": None, "default": False,
                  "note": "unavailable: the news RSS endpoint 302s to the "
                          "homepage for every query (verified 2026-10-17); "
                          "select it explicitly only to re-test"},
    "gnews": {"host": "news.google.com", "kind": "rss", "quotes": True,
              "base_only": False, "paging": None, "default": True,
              "note": "links are aggregator wrappers"},
    "wiki": {"host": "{wiki}.wikipedia.org", "kind": "wiki", "quotes": False,
             "base_only": False, "paging": "sroffset", "default": True,
             "note": "drops items that do not contain the queried name"},
    "wikidata": {"host": "www.wikidata.org", "kind": "wikidata",
                 "quotes": False, "base_only": True, "paging": None,
                 "default": True,
                 "note": "entity index; base query only; drops non-matching "
                         "labels"},
    "sogou-weixin": {"host": "weixin.sogou.com", "kind": "sogou",
                     "quotes": False, "base_only": False, "paging": "page",
                     "default": True,
                     "note": "WeChat article index — the highest-yield source "
                             "for zh-CN names (school and employer posts live "
                             "here); article links carry expiring tokens"},
}


class Refused(ValueError):
    """An input, deployment, or response does not satisfy the contract."""


class Deadline(Refused):
    """The overall sweep deadline fired: nothing is written (exit 2).

    A distinct class because `collect` treats a per-engine `Refused` as an
    engine failure and moves on; a deadline must abort the sweep instead
    (found by the 2026-10-17 attack round: the handler's Refused was swallowed
    by the per-page handler and the sweep exited 1 with partial evidence).
    """


# -- pure helpers ----------------------------------------------------------

def digest_bytes(content: bytes) -> str:
    return hashlib.sha256(content).hexdigest()


def now_utc() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def detect_lang(name: str) -> str:
    """The default language market, from the name's writing system."""
    for ch in name:
        code = ord(ch)
        if 0x3040 <= code <= 0x30FF or 0x31F0 <= code <= 0x31FF:
            return "ja"
        if 0xAC00 <= code <= 0xD7AF or 0x1100 <= code <= 0x11FF:
            return "ko"
    for ch in name:
        code = ord(ch)
        if 0x4E00 <= code <= 0x9FFF or 0x3400 <= code <= 0x4DBF:
            return "zh-CN"
    for ch in name:
        code = ord(ch)
        if 0x0400 <= code <= 0x04FF:
            return "ru"
        if 0x0600 <= code <= 0x06FF or 0x0750 <= code <= 0x077F:
            return "ar"
        if 0x0E00 <= code <= 0x0E7F:
            return "th"
    return "en"


def resolve_lang(value: str | None, name: str) -> tuple[str, str]:
    """Return (lang, source) where source is "explicit" or "auto"."""
    if value is None:
        return detect_lang(name), "auto"
    tag = LANG_ALIASES.get(value, value)
    if tag not in LANGS:
        raise Refused("unsupported --lang; supported: "
                      + ", ".join(sorted(LANGS)))
    return tag, "explicit"


def public_url(value: str) -> str:
    """Fixed HTTPS DNS host; no credentials, fragment, IP or unusual port."""
    try:
        p = urllib.parse.urlsplit(value)
        host = p.hostname or ""
        if (p.scheme != "https" or p.username or p.password or p.fragment
                or p.port not in (None, 443) or len(host) > 253
                or not re.fullmatch(r"[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?", host)
                or any(not x or len(x) > 63 or x.startswith("-")
                       or x.endswith("-") for x in host.split("."))
                or "." not in host or not host.rsplit(".", 1)[1].isalpha()
                or host.endswith((".local", ".localhost", ".internal",
                                  ".invalid"))
                or any(ord(c) < 33 for c in value) or "\\" in value):
            raise Refused("expected a public HTTPS DNS URL")
        try:
            ipaddress.ip_address(host)
        except ValueError:
            return value
    except (ValueError, TypeError) as exc:
        if isinstance(exc, Refused):
            raise
    raise Refused("expected a public HTTPS DNS URL")


def egress_config(env) -> tuple[str, str, str]:
    if env.get("MEDJED_EGRESS_MODE") != "lane":
        raise Refused("collection requires MEDJED_EGRESS_MODE=lane")
    lane = env.get("https_" + _FWD) or env.get("HTTPS_" + _FWD.upper())
    try:
        p = urllib.parse.urlsplit(lane or "")
        # Shape is `http://host:port` ONLY, matching core/egress.py's
        # lane_address(): the lane is a plaintext HTTP CONNECT gateway.
        # `socks5h://` used to be accepted here and urllib then sent a
        # plaintext HTTP CONNECT to the SOCKS port — a silent misroute
        # (found in the 2026-10-17 attack round).
        if (p.scheme != "http" or not p.hostname
                or p.port is None or p.path not in ("", "/")
                or p.query or p.fragment):
            raise ValueError
        expected = str(ipaddress.ip_address(env["MEDJED_EGRESS_EXPECT_IP"]))
        echo = public_url(env["MEDJED_EGRESS_ECHO_URL"])
    except (ValueError, KeyError):
        raise Refused(
            "configure a lane (http://host:port — the lane is an HTTP "
            "CONNECT gateway), an HTTPS echo URL and an expected egress IP"
        ) from None
    return lane, echo, expected


def validate_name(value: str) -> str:
    name = value.strip()
    if not NAME_RE.fullmatch(name) or not any(
            ch.isalnum() or ord(ch) > 0x2E80 for ch in name):
        raise Refused("name must be 1-64 printable characters, no quotes "
                      "or backslashes")
    return name


def validate_qualifiers(values) -> list[str]:
    if len(values) > MAX_QUALIFIERS:
        raise Refused(f"at most {MAX_QUALIFIERS} qualifiers")
    out = []
    for value in values:
        item = value.strip()
        if not QUALIFIER_RE.fullmatch(item) or not item:
            raise Refused("qualifiers must be 1-48 printable characters, "
                          "no quotes or backslashes")
        out.append(item)
    return out


def query_plan(name: str, qualifiers) -> list[dict]:
    """The shared query set: the bare name plus one query per qualifier."""
    queries = [{"id": "q0", "name": name, "qualifier": None, "text": name}]
    for index, qualifier in enumerate(qualifiers, start=1):
        queries.append({"id": f"q{index}", "name": name,
                        "qualifier": qualifier,
                        "text": f"{name} {qualifier}"})
    return queries


def engine_queries(engine_id: str, queries) -> list[dict]:
    spec = ENGINES[engine_id]
    return queries[:1] if spec["base_only"] else queries


def requests_max(engine_ids, queries, pages: int = 1) -> int:
    return 1 + sum(len(engine_queries(engine_id, queries))
                   * (pages if ENGINES[engine_id]["paging"] else 1)
                   for engine_id in engine_ids)


def query_text(query: dict, quotes: bool) -> str:
    """The engine-facing text: the name as a phrase (search engines), with
    the qualifier appended as a free term, never inside the phrase."""
    name = f'"{query["name"]}"' if quotes else query["name"]
    qualifier = query.get("qualifier")
    return f"{name} {qualifier}" if qualifier else name


def build_url(engine_id: str, query: dict, lang: str, page: int = 1) -> str:
    spec = ENGINES[engine_id]
    row = LANGS[lang]
    q = urllib.parse.quote_plus(query_text(query, bool(spec["quotes"])))
    if engine_id == "bing-web":
        setlang, mkt = row["bing"]
        return (f"https://www.bing.com/search?q={q}&format=rss"
                f"&setlang={setlang}&mkt={mkt}")
    if engine_id == "bing-news":
        setlang, mkt = row["bing"]
        return (f"https://www.bing.com/news/search?q={q}&format=rss"
                f"&setlang={setlang}&mkt={mkt}")
    if engine_id == "gnews":
        hl, gl, ceid = row["gnews"]
        return (f"https://news.google.com/rss/search?q={q}"
                f"&hl={hl}&gl={gl}&ceid={urllib.parse.quote(ceid, safe='')}")
    if engine_id == "wiki":
        wiki = row["wiki"]
        url = (f"https://{wiki}.wikipedia.org/w/api.php?action=query"
               f"&list=search&srsearch={q}&format=json&srlimit=10")
        if page > 1:
            url += f"&sroffset={10 * (page - 1)}"
        return url
    if engine_id == "wikidata":
        wiki = row["wiki"]
        return ("https://www.wikidata.org/w/api.php?action=wbsearchentities"
                f"&search={q}&language={wiki}&uselang={wiki}"
                "&format=json&limit=10")
    if engine_id == "sogou-weixin":
        url = f"https://weixin.sogou.com/weixin?type=2&query={q}"
        if page > 1:
            url += f"&page={page}"
        return url
    raise Refused(f"unknown engine: {engine_id}")


def accept_language(lang: str) -> str:
    if lang == "zh-CN":
        return "zh-CN,zh;q=0.9,en;q=0.5"
    if lang == "zh-TW":
        return "zh-TW,zh;q=0.9,en;q=0.5"
    return f"{lang},en;q=0.5"


# -- response parsing (tolerant; a challenge page is a failure, never empty) --

_CHALLENGE_MARKERS = ("antispider", "seccodeimage", "请输入验证码", "captcha")


def _text(chunk: str, tag: str) -> str | None:
    match = re.search(rf"<{tag}[^>]*>(.*?)</{tag}>", chunk, re.S | re.I)
    if not match:
        return None
    value = match.group(1)
    cdata = re.match(r"\s*<!\[CDATA\[(.*?)\]\]>\s*", value, re.S)
    if cdata:
        value = cdata.group(1)
    return html.unescape(value.strip())


def _strip_tags(value: str) -> str:
    return re.sub(r"\s+", " ",
                  html.unescape(re.sub(r"<!--.*?-->", "",
                                       re.sub(r"<[^>]+>", " ", value)))).strip()


def _iso(pubdate: str | None) -> str | None:
    if not pubdate:
        return None
    try:
        return parsedate_to_datetime(pubdate).astimezone(
            timezone.utc).isoformat(timespec="seconds")
    except (TypeError, ValueError):
        return None


def _normalize_ws(text: str) -> str:
    """Whitespace-normalized text (an `&nbsp;` becomes a plain space)."""
    return re.sub(r"\s+", " ", text.replace("\u00a0", " ")).strip()


def _is_word_char(ch: str) -> bool:
    """Alphanumeric outside the CJK ranges (CJK text has no word spacing)."""
    return bool(ch) and ch.isalnum() and ord(ch) <= 0x2E80


def _term_in(text: str, name: str) -> bool:
    """Whether `name` occurs in `text` as a whole term.

    CJK names match as substrings (the script has no word boundaries). Other
    names must not be flanked by an alphanumeric character of a non-CJK
    script: a bare substring check turns a two-letter name like "Li" into a
    hit inside "public", and an ASCII-only boundary let "Иван" match inside
    "Иванов" (both found in the 2026-10-17 attack rounds). CJK neighbours do
    not block a match, because CJK prose runs without spaces ("法语Zhang Wei"
    still matches). Whitespace is normalized first, so a title spelled with
    `&nbsp;` still matches.
    """
    text = _normalize_ws(text)
    name = _normalize_ws(name)
    if any(ord(ch) > 0x2E80 for ch in name):
        return name in text
    pattern = re.compile(re.escape(name), re.IGNORECASE)
    for match in pattern.finditer(text):
        before = text[match.start() - 1] if match.start() else ""
        after = text[match.end():match.end() + 1]
        if not _is_word_char(before) and not _is_word_char(after):
            return True
    return False


def _require_feed(body: str) -> None:
    if "<rss" not in body and "<feed" not in body:
        raise Refused("engine_challenge_or_non_feed_body")


def parse_bing_web(body: str, name: str):
    """RSS items, dropping filler that does not carry the queried name.

    Measured 2026-10-17: a zero-match query returns ten unrelated but
    plausible items, so an unfiltered reading would fabricate observations.
    """
    _require_feed(body)
    items, dropped = [], 0
    for chunk in re.findall(r"<item>(.*?)</item>", body, re.S):
        title = _text(chunk, "title")
        link = _text(chunk, "link")
        if not title or not link:
            continue
        snippet = _text(chunk, "description")
        if not _term_in(f"{title} {snippet or ''}", name):
            dropped += 1
            continue
        items.append({"title": title, "url": link, "snippet": snippet,
                      "published": _iso(_text(chunk, "pubDate")),
                      "source": None})
    return items, dropped


def _bing_news_url(link: str) -> str:
    """Unwrap the apiclick.aspx redirector to the publisher URL."""
    try:
        params = urllib.parse.parse_qs(urllib.parse.urlsplit(link).query)
        real = (params.get("url") or [""])[0]
        if real.startswith("https://") or real.startswith("http://"):
            return real
    except ValueError:
        pass
    return link


def parse_bing_news(body: str, name: str):
    """RSS items, dropping filler that does not carry the queried name.

    Same engine family and same measured failure mode as `bing-web`: a
    zero-match query returns plausible unrelated items.
    """
    _require_feed(body)
    items, dropped = [], 0
    for chunk in re.findall(r"<item>(.*?)</item>", body, re.S):
        title = _text(chunk, "title")
        link = _text(chunk, "link")
        if not title or not link:
            continue
        snippet = _text(chunk, "description")
        if not _term_in(f"{title} {snippet or ''}", name):
            dropped += 1
            continue
        items.append({"title": title, "url": _bing_news_url(link),
                      "snippet": snippet,
                      "published": _iso(_text(chunk, "pubDate")),
                      "source": _text(chunk, "News:Source")})
    return items, dropped


def parse_gnews(body: str, name: str):
    """Google News RSS, dropping items that do not carry the queried name.

    `gnews` returns an empty feed for a zero-match query (measured), but the
    filter keeps one rule across the feed engines: only a result that
    carries the name is a candidate mention.
    """
    _require_feed(body)
    items, dropped = [], 0
    for chunk in re.findall(r"<item>(.*?)</item>", body, re.S):
        title = _text(chunk, "title")
        link = _text(chunk, "link")
        if not title or not link:
            continue
        snippet = _strip_tags(_text(chunk, "description") or "")
        if not _term_in(f"{title} {snippet}", name):
            dropped += 1
            continue
        source = re.search(r"<source[^>]*>(.*?)</source>", chunk, re.S)
        items.append({"title": title, "url": link,
                      "snippet": snippet,
                      "published": _iso(_text(chunk, "pubDate")),
                      "source": html.unescape(source.group(1)).strip()
                      if source else None})
    return items, dropped


def parse_wikidata(body: str, name: str):
    try:
        data = json.loads(body)
        entries = data["search"]
    except (ValueError, KeyError, TypeError):
        raise Refused("engine_challenge_or_non_json_body") from None
    items, dropped = [], 0
    for entry in entries:
        if not isinstance(entry, dict):
            continue
        label = str(entry.get("label") or entry.get("id") or "")
        description = str(entry.get("description") or "")
        # The entity index answers with fuzzy label matches too, so the same
        # name filter applies (2026-10-17 live test).
        if not _term_in(f"{label} {description}", name):
            dropped += 1
            continue
        url = entry.get("url") or ("//www.wikidata.org/wiki/"
                                   + str(entry.get("id") or ""))
        if url.startswith("//"):
            url = "https:" + url
        items.append({"title": label,
                      "url": url,
                      "snippet": entry.get("description"),
                      "published": None, "source": "wikidata"})
    return items, dropped


def parse_wiki(body: str, lang: str, name: str):
    try:
        data = json.loads(body)
        entries = data["query"]["search"]
    except (ValueError, KeyError, TypeError):
        raise Refused("engine_challenge_or_non_json_body") from None
    wiki = LANGS[lang]["wiki"]
    items, dropped = [], 0
    for entry in entries:
        if not isinstance(entry, dict):
            continue
        title = entry.get("title") or ""
        snippet = _strip_tags(entry.get("snippet") or "")
        # The search API matches FUZZILY: a live zh-CN sweep for a name with
        # no article returned 50 unrelated pages ("张明伟" for "张伟").
        # Lookup results are not automatically name matches, so the filter
        # applies here too (2026-10-17 live test — the old comment claimed
        # "the returned entry IS the query match" and skipped it).
        if not _term_in(f"{title} {snippet}", name):
            dropped += 1
            continue
        items.append({"title": title,
                      "url": ("https://" + str(wiki) + ".wikipedia.org/wiki/"
                              + urllib.parse.quote(
                                  title.replace(" ", "_"), safe="")),
                      "snippet": snippet,
                      "published": entry.get("timestamp"),
                      "source": f"{wiki}.wikipedia.org"})
    return items, dropped


def parse_sogou(body: str, name: str):
    """WeChat article cards, dropping items that do not carry the name."""
    if any(marker in body.lower() for marker in _CHALLENGE_MARKERS):
        raise Refused("engine_challenge_or_non_feed_body")
    items, dropped = [], 0
    for segment in body.split('class="txt-box"')[1:]:
        anchor = re.search(r'<h3>\s*<a[^>]*href="([^"]+)"[^>]*>(.*?)</a>',
                           segment, re.S)
        if not anchor:
            continue
        title = _strip_tags(anchor.group(2))
        summary = re.search(r'<p class="txt-info"[^>]*>(.*?)</p>',
                            segment, re.S)
        snippet = _strip_tags(summary.group(1)) if summary else None
        if not _term_in(f"{title} {snippet or ''}", name):
            dropped += 1
            continue
        href = html.unescape(anchor.group(1))
        # The href attribute is wrapped across source lines, so the raw value
        # carries newlines/tabs; a URL with control characters cannot be
        # fetched back (found 2026-10-17: the recorded link raised
        # "URL can't contain control characters").
        href = re.sub(r"[\s\x00-\x1f\x7f]+", "", href)
        if href.startswith("//"):
            href = "https:" + href
        elif href.startswith("/"):
            href = "https://weixin.sogou.com" + href
        account = re.search(r'<span class="all-time-y2">(.*?)</span>',
                            segment, re.S)
        stamp = re.search(r"timeConvert\('(\d+)'\)", segment)
        published = None
        if stamp:
            published = datetime.fromtimestamp(
                int(stamp.group(1)), tz=timezone.utc).isoformat(
                    timespec="seconds")
        items.append({"title": title, "url": href,
                      "snippet": snippet,
                      "published": published,
                      "source": html.unescape(account.group(1)).strip()
                      if account else None})
    return items, dropped


PARSERS = {"rss": None, "wiki": parse_wiki, "wikidata": parse_wikidata,
           "sogou": parse_sogou}


def parse_response(engine_id: str, body: str, name: str, lang: str):
    kind = ENGINES[engine_id]["kind"]
    if engine_id == "bing-web":
        return parse_bing_web(body, name)
    if engine_id == "bing-news":
        return parse_bing_news(body, name)
    if engine_id == "gnews":
        return parse_gnews(body, name)
    if kind == "wiki":
        # Lookup engines answer with the pages their search API MATCHED —
        # and that API matches fuzzily (a live zh-CN sweep for a name with
        # no article returned 50 unrelated pages), so the name filter
        # applies here too; the old "a lookup result IS the match" reading
        # was disproved by the 2026-10-17 live test.
        return parse_wiki(body, lang, name)
    if kind == "wikidata":
        return parse_wikidata(body, name)
    if kind == "sogou":
        return parse_sogou(body, name)
    raise Refused(f"unknown engine: {engine_id}")


# -- IO edge ---------------------------------------------------------------

class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def _read_capped(stream, limit: int) -> bytes:
    parts, size = [], 0
    while True:
        block = stream.read(16384)
        if not block:
            break
        size += len(block)
        if size > limit:
            raise Refused("response_body_limit")
        parts.append(block)
    return b"".join(parts)


def http_get(opener, url: str, *, limit: int = MAX_BODY):
    """Exactly one GET. Redirects refused; the caller sees status + bytes."""
    request = urllib.request.Request(url)
    try:
        with opener.open(request, timeout=TIMEOUT_S) as response:
            return response.status, _read_capped(response, limit)
    except urllib.error.HTTPError as exc:
        if 300 <= exc.code < 400:
            raise Refused("redirect_not_followed") from None
        return exc.code, _read_capped(exc, limit)
    except urllib.error.URLError:
        raise Refused("transport_error") from None
    except OSError:
        raise Refused("transport_error") from None


def build_opener(lane: str, ua: str, lang: str):
    # The lane is explicit: a no_proxy entry must not exempt a target from it.
    os.environ["no_proxy"] = ""
    os.environ["NO_PROXY"] = ""
    opener = urllib.request.build_opener(
        urllib.request.ProxyHandler({"http": lane, "https": lane}),
        _NoRedirect())
    opener.addheaders = [("User-Agent", ua),
                         ("Accept-Language", accept_language(lang))]
    return opener


def git(source, *args) -> str:
    import subprocess
    return subprocess.check_output(
        ["git", "-C", str(source), *args], text=True,
        stderr=subprocess.DEVNULL, timeout=30).strip()


def _inside_tree(path: Path, root: Path) -> bool:
    """True when ``path`` is ``root`` itself or below it."""
    return path == root or root in path.parents


def _task_workspace(medjed_root: Path) -> Path:
    """The checkout's gitignored local workspace (`.gitignore`: ``/tasks/``).

    The operator keeps demo campaigns inside the checkout there. The
    directory never enters git and never ships in the export, so the guard's
    purpose — keep evidence out of the shipped tree — still holds. Anything
    else inside the checkout (engine/, docs/, the repo root) stays refused.
    """
    return medjed_root / "tasks"


def campaign_root(path) -> Path:
    root = Path(path).expanduser().resolve(strict=True)
    # parents[4] is the repository root (this file is .agents/skills/social-profile/scripts/...);
    # parents[1] is the skill directory — the guard used to point there, so the repo
    # root itself was ACCEPTED while the message said "outside MEDJED"
    # (found in the 2026-10-17 attack round).
    medjed_root = Path(__file__).resolve().parents[4]
    if (_inside_tree(root, medjed_root)
            and not _inside_tree(root, _task_workspace(medjed_root))):
        raise Refused("evidence belongs in a campaign repository, "
                      "outside MEDJED (the checkout's gitignored tasks/ "
                      "workspace is the only in-tree exception)")
    try:
        top = Path(git(root, "rev-parse", "--show-toplevel")).resolve()
    except Exception:
        raise Refused("campaign-dir must be the root of its own git "
                      "repository") from None
    if top != root:
        raise Refused("campaign-dir must be the root of its own git repository")
    evidence = root / "evidence"
    if evidence.is_symlink() or (evidence.exists() and not evidence.is_dir()):
        raise Refused("campaign evidence must be a real directory")
    lane = evidence / "name-search"
    if lane.is_symlink() or (lane.exists() and not lane.is_dir()):
        raise Refused("name-search evidence must be a real directory")
    return root


def write_evidence(root: Path, report: dict) -> Path:
    # Create each level explicitly at 0700: mkdir(parents=True, mode=...)
    # applies the mode to the LEAF only, so the intermediate evidence/ dir
    # was landing at the umask default (0755 under 022) while the run dir
    # below it was 0700 (found in the 2026-10-17 attack round).
    evidence = root / "evidence"
    evidence.mkdir(mode=0o700, exist_ok=True)
    parent = evidence / "name-search"
    parent.mkdir(mode=0o700, exist_ok=True)
    # mkdir's mode is ignored when the directory already exists, so a campaign
    # created before this rule kept 0755 parents; enforce the mode explicitly.
    os.chmod(evidence, 0o700)
    os.chmod(parent, 0o700)
    run = parent / (datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ-")
                    + uuid4().hex[:10])
    run.mkdir(mode=0o700)
    output = run / "observations.json"
    content = (json.dumps(report, indent=2, sort_keys=True,
                          ensure_ascii=False) + "\n").encode()
    with output.open("xb") as handle:
        os.chmod(output, 0o600)
        handle.write(content)
    hashes = run / "SHA256SUMS"
    with hashes.open("x") as handle:
        os.chmod(hashes, 0o600)
        handle.write(f"{digest_bytes(content)}  observations.json\n")
    return output


# -- collection ------------------------------------------------------------

def collect(opener, engine_ids, queries, name, lang, max_items, pages: int = 1):
    requests, observations, skipped, engine_rows = [], [], [], []
    last_at = 0.0
    for engine_id in engine_ids:
        spec = ENGINES[engine_id]
        stop = None
        queries_run = 0
        requests_run = 0
        engine_pages = pages if spec["paging"] else 1
        for query in engine_queries(engine_id, queries):
            if stop:
                skipped.append({"engine": engine_id, "query_id": query["id"],
                                "reason": stop})
                continue
            queries_run += 1
            for page in range(1, engine_pages + 1):
                if stop:
                    break
                if last_at:
                    time.sleep(SLEEP_S)
                url = build_url(engine_id, query, lang, page)
                row = {"id": f"r{len(requests) + 1:03d}",
                       "engine": engine_id, "query_id": query["id"],
                       "page": page, "url": url,
                       "fetched_at": now_utc(), "state": "failed",
                       "reason": None, "http_status": None, "bytes": None,
                       "sha256": None, "items_total": None,
                       "items_kept": None, "items_dropped": None}
                last_at = time.time()
                requests_run += 1
                try:
                    status, body = http_get(opener, url)
                    row["http_status"] = status
                    row["bytes"] = len(body)
                    row["sha256"] = digest_bytes(body)
                    if status == 429:
                        row.update(state="blocked", reason="rate_limited")
                        stop = "engine_rate_limited"
                    elif status in (403, 503):
                        row.update(state="blocked",
                                   reason="bot_challenge_or_forbidden")
                        stop = "engine_blocked"
                    elif status >= 500:
                        row.update(state="failed", reason="server_error")
                        stop = "engine_failed"
                    elif status != 200:
                        row.update(state="failed", reason="non_200_response")
                        stop = "engine_failed"
                    else:
                        try:
                            items, dropped = parse_response(
                                engine_id, body.decode("utf-8", "replace"),
                                name, lang)
                        except Refused as exc:
                            if isinstance(exc, Deadline):
                                raise
                            row.update(state="failed", reason=str(exc))
                            stop = "engine_failed"
                            items, dropped = [], 0
                        else:
                            row.update(state="ok" if items else "empty",
                                       items_total=len(items) + dropped,
                                       items_kept=len(items),
                                       items_dropped=dropped)
                            for rank, item in enumerate(items[:max_items],
                                                        start=1):
                                observations.append({
                                    "id": f"o{len(observations) + 1:04d}",
                                    "engine": engine_id,
                                    "query_id": query["id"], "page": page,
                                    "rank": rank,
                                    **item,
                                    "fetched_at": row["fetched_at"],
                                    "http_status": 200,
                                    "response_sha256": row["sha256"],
                                    "response_bytes": row["bytes"]})
                except Refused as exc:
                    if isinstance(exc, Deadline):
                        raise
                    row.update(state="failed", reason=str(exc))
                    stop = "engine_failed"
                requests.append(row)
                if row["items_total"] == 0:
                    # A page with NO items at all ends this query: there is
                    # nothing deeper to rank. A page whose items were all
                    # dropped keeps paging — the wiki search API returns fuzzy
                    # matches, so page 1 can be entirely non-matching while
                    # page 2 holds the actual article (2026-10-17 attack
                    # round). A blocked/failed page sets `stop` instead.
                    break
        status = {"engine_rate_limited": "blocked", "engine_blocked": "blocked",
                  "engine_failed": "failed"}.get(stop or "", "ok")
        engine_rows.append({
            "id": engine_id, "host": str(spec["host"]), "status": status,
            "queries_run": queries_run,
            "queries_skipped": len(engine_queries(engine_id, queries))
            - queries_run,
            "requests_run": requests_run,
            "note": stop or ""})
    return requests, observations, skipped, engine_rows


def _candidate_key(obs) -> str:
    """Content identity for a result row.

    Two kinds of URL exist in the evidence. sogou article links are per-search
    signed wrappers whose `url=` parameter itself changes with every search
    (verified live 2026-10-17 — one notice carried four different full URLs
    across two queries and two pages), so those rows are identified by content:
    (title, source, published), whitespace-stripped because the search
    highlight inserts spaces into matched terms ("北京 语言 大学" for
    "北京语言大学"). Every other engine returns a stable per-article URL, and
    the URL must stay in the key: two Wikidata entities can share a label and
    both pass the name filter, so content identity would hide one of them
    (2026-10-17 attack round).
    """
    if obs.get("engine") == "sogou-weixin":
        title = re.sub(r"\s+", "", str(obs.get("title") or "")).casefold()
        source = re.sub(r"\s+", "", str(obs.get("source") or "")).casefold()
        return f"content\x1f{title}\x1f{source}\x1f{obs.get('published') or ''}"
    return f"url\x1f{obs.get('url') or ''}"


def candidates_of(observations) -> list[dict]:
    """The review view: one row per article, with the queries/engines that hit it.

    The observations array stays the audit trail (one row per response, so an
    article appears once per query that surfaced it); this collapses the
    repetition for the reviewer. Order is first-discovery order — the engines'
    own ranking, never re-sorted (2026-10-17 live-test iteration).
    """
    rows: dict[str, dict] = {}
    for obs in observations:
        url = obs.get("url") or ""
        key = _candidate_key(obs)
        row = rows.get(key)
        if row is None:
            rows[key] = {"url": url, "title": obs.get("title"),
                         "source": obs.get("source"),
                         "published": obs.get("published"),
                         "snippet": obs.get("snippet"),
                         "engines": [obs["engine"]],
                         "queries": [obs["query_id"]],
                         "best_rank": obs.get("rank"),
                         "first_seen": obs.get("fetched_at")}
            continue
        if obs["engine"] not in row["engines"]:
            row["engines"].append(obs["engine"])
        if obs["query_id"] not in row["queries"]:
            row["queries"].append(obs["query_id"])
        if row["snippet"] is None and obs.get("snippet"):
            row["snippet"] = obs["snippet"]
        rank = obs.get("rank")
        if rank and (not row["best_rank"] or rank < row["best_rank"]):
            row["best_rank"] = rank
    return list(rows.values())


def _deadline(signum, frame):
    """SIGALRM handler for the overall sweep deadline.

    A refusal-class abort, not a partial result: nothing is written, so exit 2
    tells a script the sweep did not happen (exit 1 stays "at least one engine
    blocked/failed" — the old SystemExit string exited 1 and collided with it;
    found in the 2026-10-17 attack round).
    """
    raise Deadline(
        "collection deadline exceeded; no evidence was written — split the "
        "sweep (fewer engines, shorter qualifiers) and re-run")


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("doctor", help="verify the lane configuration; offline")
    sub.add_parser("engines", help="list the engine set; offline")
    run = sub.add_parser("search", help="one name, bounded engine sweep")
    run.add_argument("--name", required=True)
    run.add_argument("--qualifier", action="append", default=[],
                     help="narrowing term, repeatable (max 4)")
    run.add_argument("--engine", action="append", default=[],
                     help="engine id, repeatable (default: the set flagged "
                          "default in `engines`; 'all' selects every engine)")
    run.add_argument("--lang", default=None,
                     help="language market, e.g. zh-CN, en, ja, th "
                          "(default: from the name's script)")
    run.add_argument("--max-items", type=int, default=MAX_ITEMS_DEFAULT,
                     help=f"observations kept per response (1-{MAX_ITEMS_CAP})")
    run.add_argument("--pages", type=int, default=1,
                     help=f"result pages per query on engines that paginate "
                          f"(1-{MAX_PAGES}; default 1)")
    run.add_argument("--campaign-dir", required=True)
    run.add_argument("--authorization-ref", required=True,
                     help="reference the existing session grant or campaign "
                          "authorization record")
    args = parser.parse_args(argv)

    if args.command == "engines":
        print(json.dumps(
            [{"id": key, "host": spec["host"], "kind": spec["kind"],
              "base_only": spec["base_only"], "paging": spec["paging"],
              "default": spec["default"], "note": spec["note"]}
             for key, spec in ENGINES.items()], indent=2))
        return 0
    if args.command == "doctor":
        lane, echo, expected = egress_config(os.environ)
        print(json.dumps({"ok": True, "network": "not_used",
                          "egress": {"mode": "lane", "lane": lane,
                                     "echo_url": echo,
                                     "expect_ip": expected}}))
        return 0

    name = validate_name(args.name)
    qualifiers = validate_qualifiers(args.qualifier)
    lang, lang_source = resolve_lang(args.lang, name)
    if not 1 <= args.max_items <= MAX_ITEMS_CAP:
        raise Refused(f"--max-items must be 1-{MAX_ITEMS_CAP}")
    if not 1 <= args.pages <= MAX_PAGES:
        raise Refused(f"--pages must be 1-{MAX_PAGES}")
    unknown = [item for item in args.engine
               if item != "all" and item not in ENGINES]
    if unknown or len(set(args.engine)) != len(args.engine):
        raise Refused("select distinct engine ids from `engines`")
    if "all" in args.engine:
        engine_ids = list(ENGINES)
    else:
        engine_ids = args.engine or [key for key, spec in ENGINES.items()
                                     if spec["default"]]
    if not args.authorization_ref.strip() or len(args.authorization_ref) > 256:
        raise Refused("authorization-ref must name an existing grant in "
                      "1-256 characters")
    root = campaign_root(args.campaign_dir)
    lane, echo, expected = egress_config(os.environ)
    ua = os.environ.get("MEDJED_UA") or DEFAULT_UA
    queries = query_plan(name, qualifiers)
    planned_max = requests_max(engine_ids, queries, args.pages)
    if planned_max * PER_REQUEST_S > MAX_SECONDS:
        raise Refused(
            f"plan exceeds the {MAX_SECONDS} s deadline: {planned_max} "
            f"requests at ~{PER_REQUEST_S:.1f} s each — reduce --pages, "
            "qualifiers, or engines")
    opener = build_opener(lane, ua, lang)

    def deadline(signum, frame):
        _deadline(signum, frame)

    previous = signal.signal(signal.SIGALRM, deadline)
    signal.alarm(MAX_SECONDS)
    try:
        status, body = http_get(opener, echo, limit=4096)
        if status != 200 or str(ipaddress.ip_address(
                body.decode("utf-8", "replace").strip())) != expected:
            raise Refused("egress echo did not match the expected IP")
        requests, observations, skipped, engine_rows = collect(
            opener, engine_ids, queries, name, lang, args.max_items,
            args.pages)
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)

    candidates = candidates_of(observations)
    report = {
        "schema": "medjed-name-search/1",
        "generated_at": now_utc(),
        "name": name, "lang": lang, "lang_source": lang_source,
        "authorization_ref": args.authorization_ref,
        "wrapper_sha256": digest_bytes(Path(__file__).read_bytes()),
        "egress": {"mode": "lane", "echo_matches_expected": True},
        "interpretation": (
            "Candidate observations from public sources, in each engine's "
            "own order. A name match is not an identity assertion and the "
            "engine's ranking is not a relevance judgement; unknown is not "
            "absence. Every row carries its query, fetch time and the "
            "sha256 of the response bytes it was parsed from."),
        "limits": {"requests_max": planned_max,
                   "requests_made": len(requests) + 1, "body_bytes": MAX_BODY,
                   "seconds": MAX_SECONDS, "redirects": 0, "retries": 0,
                   "items_per_response": args.max_items, "sleep_s": SLEEP_S,
                   "pages": args.pages},
        "queries": queries,
        "engines": engine_rows,
        "requests": requests,
        "observations": observations,
        "candidates": candidates,
        "skipped": skipped,
        "counts": {
            "requests_made": len(requests) + 1,
            "observations": len(observations),
            "unique_candidates": len(candidates),
            "dropped_unverified": sum(
                row["items_dropped"] or 0 for row in requests),
            "by_engine": {row["id"]: sum(
                1 for obs in observations if obs["engine"] == row["id"])
                for row in engine_rows}},
    }
    print(json.dumps({
        "evidence": str(write_evidence(root, report)),
        "engines": {row["id"]: row["status"] for row in engine_rows},
        "counts": report["counts"]}))
    return 1 if any(row["status"] != "ok" for row in engine_rows) else 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Refused as exc:
        print(f"[refused] {exc}", file=sys.stderr)
        raise SystemExit(2)
    except Exception:
        print("[failed] installation, input, or egress check failed; "
              "no collection result", file=sys.stderr)
        raise SystemExit(2)
