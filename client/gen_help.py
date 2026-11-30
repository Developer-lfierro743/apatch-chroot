"""Generate the Go CLI's embedded help from the existing command catalog."""

import json
from pathlib import Path

from pages import FRONT_NOTES, FRONT_NOTES_PAGE2, HELP_PAGES, TOP_COMMANDS, TOP_COMMANDS_PAGE2

catalog = {
    "front": TOP_COMMANDS,
    "front_notes": FRONT_NOTES,
    "page2": TOP_COMMANDS_PAGE2,
    "page2_notes": FRONT_NOTES_PAGE2,
    "pages": HELP_PAGES,
}
Path(__file__).with_name("help.json").write_text(
    json.dumps(catalog, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
)
