#!/usr/bin/env python3
"""Convert .docx files to .md using a simple structural extraction.

Preserves:
- Headings (paragraphs with style Heading 1..6) -> # / ## / ...
- Bold/italic runs -> **bold** / *italic*
- Tables -> pipe tables
- Bullet/numbered list paragraphs (best effort)
- Empty paragraphs -> blank lines for paragraph breaks

Usage:
    python3 docx_to_md.py INPUT.docx OUTPUT.md
"""

from __future__ import annotations

import sys
from pathlib import Path

from docx import Document
from docx.oxml.ns import qn


def style_to_heading_level(style_name: str) -> int | None:
    """Return 1..6 if the style is a heading, else None."""
    if not style_name:
        return None
    name = style_name.lower().strip()
    if name.startswith("heading"):
        # "Heading 1" -> 1
        parts = name.split()
        if len(parts) >= 2 and parts[1].isdigit():
            return int(parts[1])
    # Some docs use Spanish titles like "Titulo 1"
    if name.startswith("titulo") or name.startswith("título"):
        parts = name.split()
        if len(parts) >= 2 and parts[1].isdigit():
            return int(parts[1])
    return None


def is_list_paragraph(paragraph) -> str | None:
    """Return 'ul', 'ol', or None for a paragraph that is part of a list."""
    pPr = paragraph._p.find(qn("w:pPr"))
    if pPr is None:
        return None
    numPr = pPr.find(qn("w:numPr"))
    if numPr is None:
        return None
    ilvl = numPr.find(qn("w:ilvl"))
    numId = numPr.find(qn("w:numId"))
    if numId is None:
        return None
    # Try to inspect numbering format
    return "ol"  # Could be ordered or unordered; we refine later.


def render_runs(paragraph) -> str:
    """Render runs of a paragraph with bold/italic markers."""
    parts: list[str] = []
    for run in paragraph.runs:
        text = run.text or ""
        if not text:
            continue
        if run.bold and run.italic:
            parts.append(f"***{text}***")
        elif run.bold:
            parts.append(f"**{text}**")
        elif run.italic:
            parts.append(f"*{text}*")
        else:
            parts.append(text)
    return "".join(parts).strip()


def convert(docx_path: Path, md_path: Path) -> None:
    doc = Document(str(docx_path))
    lines: list[str] = []
    list_buffer: list[tuple[str, int, str]] = []  # (kind, level, text)
    last_was_blank = False

    def flush_list():
        nonlocal list_buffer
        if not list_buffer:
            return
        for kind, _level, text in list_buffer:
            if kind == "ol":
                lines.append(f"1. {text}")
            else:
                lines.append(f"- {text}")
        list_buffer = []

    def add_blank():
        nonlocal last_was_blank
        if not last_was_blank and lines and lines[-1] != "":
            lines.append("")
            last_was_blank = True

    body_elements = list(doc.element.body)
    # We need ordered iteration over paragraphs and tables. python-docx exposes
    # doc.paragraphs and doc.tables separately; iterate body in document order.

    for child in body_elements:
        tag = child.tag.split("}")[-1]
        if tag == "p":
            # Find matching python-docx paragraph by iterating
            paragraph = None
            for p in doc.paragraphs:
                if p._p is child:
                    paragraph = p
                    break
            if paragraph is None:
                continue
            style_name = paragraph.style.name if paragraph.style else ""
            level = style_to_heading_level(style_name)
            text = render_runs(paragraph)
            list_kind = is_list_paragraph(paragraph)

            # If we hit a heading or non-list paragraph, end any open list
            if level is not None or list_kind is None:
                flush_list()

            if level is not None:
                add_blank()
                lines.append("#" * max(1, min(6, level)) + " " + text)
                lines.append("")
                last_was_blank = False
            elif list_kind is not None:
                # Heuristic: numbered list if numbering id maps to decimal
                numId = paragraph._p.find(qn("w:pPr")).find(qn("w:numPr")).find(qn("w:numId"))
                num_val = numId.get(qn("w:val")) if numId is not None else None
                kind = "ol" if num_val and "decimal" in (paragraph.style.name or "").lower() else list_kind
                # Without numbering.xml inspection, default to unordered if it
                # carries a bullet character prefix.
                stripped = text.lstrip()
                if stripped.startswith(("•", "·", "○", "▪", "-")):
                    kind = "ul"
                # Heuristic fallback: if text starts with a digit followed by
                # a dot or paren, treat as ordered.
                import re
                if re.match(r"^\d+[\.\)]\s", stripped):
                    kind = "ol"
                list_buffer.append((kind, 0, text))
            else:
                if text:
                    add_blank() if last_was_blank is False and lines and lines[-1] != "" else None
                    lines.append(text)
                    lines.append("")
                    last_was_blank = False
                else:
                    # Blank paragraph
                    add_blank()
        elif tag == "tbl":
            flush_list()
            # Find matching table
            table = None
            for t in doc.tables:
                if t._tbl is child:
                    table = t
                    break
            if table is None:
                continue
            add_blank()
            rows = []
            for row in table.rows:
                cells = []
                for cell in row.cells:
                    cell_text = "\n".join(p.text for p in cell.paragraphs).strip()
                    cell_text = cell_text.replace("|", "\\|").replace("\n", " ")
                    cells.append(cell_text)
                rows.append(cells)
            if not rows:
                continue
            header = rows[0]
            n_cols = max(len(r) for r in rows)
            header = (header + [""] * n_cols)[:n_cols]
            lines.append("| " + " | ".join(header) + " |")
            lines.append("| " + " | ".join("---" for _ in header) + " |")
            for r in rows[1:]:
                r = (r + [""] * n_cols)[:n_cols]
                lines.append("| " + " | ".join(r) + " |")
            lines.append("")
            last_was_blank = False

    flush_list()
    md_path.write_text("\n".join(lines).rstrip() + "\n", encoding="utf-8")


def main(argv: list[str]) -> int:
    if len(argv) != 3:
        print(__doc__)
        return 1
    convert(Path(argv[1]), Path(argv[2]))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))