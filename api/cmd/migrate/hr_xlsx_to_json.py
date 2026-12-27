#!/usr/bin/env python3
"""
Convert the HR master spreadsheet (.xlsx) into the JSON
shape that `cmd/migrate -import-hr` consumes.

Why a Python step: parsing .xlsx in Go would pull in a heavy dep for a
one-off operational task. Python with openpyxl handles it in ~30 lines.

Usage:
  python3 hr_xlsx_to_json.py /path/to/employees.xlsx > hr.json

The script reads the "Структура" sheet (the main employee roster) and
emits a JSON array with one object per employee:

  {
    "email": "ivan.petrenko@example.com",     // matching key for OpsCore users
    "name": "Петренко Іван",
    "position": "СЕО",
    "department": "Адміністративний",
    "hireDate": "2024-01-15",            // YYYY-MM-DD
    "birthDate": "1990-01-01",
    "phone": "+380501112233",
    "telegram": "@ivan_petrenko",
    "city": "Київ",
    "workFormat": "Гібрид"
  }

Empty / missing fields are omitted from the output. The Go side treats
missing fields as "leave alone" so re-running the import is idempotent.
"""

import json
import sys
from datetime import datetime, date

try:
    import openpyxl
except ImportError:
    print("error: openpyxl not installed (pip install openpyxl)", file=sys.stderr)
    sys.exit(1)


# Column index → JSON key. Indexes match the "Структура" sheet header.
COLS = {
    0:  "name",        # ПІБ
    1:  "department",  # Відділ
    2:  "position",    # Посада
    3:  "hireDate",    # Дата прийому
    11: "birthDate",   # Дата народження
    16: "telegram",    # Телеграм
    17: "workPhone",   # Робочий номер телефона
    18: "email",       # Робоча електронна пошта  (matching key)
    19: "personalPhone",  # Особистий номер телефона
    8:  "city",        # Місто
    6:  "workFormat",  # Формат роботи
}


def fmt_date(v):
    """Accept datetime/date or ISO string, return YYYY-MM-DD or None."""
    if v is None:
        return None
    if isinstance(v, (datetime, date)):
        return v.strftime("%Y-%m-%d")
    s = str(v).strip()
    if not s:
        return None
    # Already a date string?
    for fmt in ("%Y-%m-%d", "%Y-%m-%dT%H:%M:%S", "%d.%m.%Y", "%d/%m/%Y"):
        try:
            return datetime.strptime(s.split("T")[0], "%Y-%m-%d").strftime("%Y-%m-%d") if "-" in s else datetime.strptime(s, fmt).strftime("%Y-%m-%d")
        except Exception:
            continue
    return None


def fmt_phone(v):
    """Normalise to '+<digits>' (Ukraine / Poland numbers were stored as
    raw int in xlsx). None / blank → None."""
    if v is None:
        return None
    s = str(v).strip()
    if not s:
        return None
    # Strip '.0' that openpyxl tacks onto integer-cast cells
    if s.endswith(".0"):
        s = s[:-2]
    digits = "".join(ch for ch in s if ch.isdigit())
    if not digits:
        return None
    return "+" + digits


def main():
    if len(sys.argv) < 2:
        print("usage: hr_xlsx_to_json.py <path-to-xlsx>", file=sys.stderr)
        sys.exit(1)

    wb = openpyxl.load_workbook(sys.argv[1], data_only=True)
    if "Структура" not in wb.sheetnames:
        print(f"error: sheet 'Структура' not found. Available: {wb.sheetnames}", file=sys.stderr)
        sys.exit(1)
    ws = wb["Структура"]

    out = []
    seen_emails = set()
    rows_seen = 0
    for row in ws.iter_rows(min_row=2, values_only=True):  # skip header
        rows_seen += 1
        # Skip fully-empty rows (the sheet's max_row is huge but mostly blank)
        if not any(c not in (None, "") for c in row):
            continue
        rec = {}
        for idx, key in COLS.items():
            if idx >= len(row):
                continue
            v = row[idx]
            if v is None:
                continue
            if key in ("hireDate", "birthDate"):
                v = fmt_date(v)
            elif key in ("workPhone", "personalPhone"):
                v = fmt_phone(v)
            elif isinstance(v, str):
                v = v.strip()
            if v in (None, ""):
                continue
            rec[key] = v

        # Dedup: prefer the first row per email (sheet sometimes has
        # historical rows at the bottom).
        email = rec.get("email", "").lower()
        if not email:
            print(f"warn: row {rows_seen+1} skipped — no work email (name={rec.get('name','?')})", file=sys.stderr)
            continue
        if email in seen_emails:
            print(f"warn: duplicate email {email} — keeping first occurrence", file=sys.stderr)
            continue
        seen_emails.add(email)

        # Collapse work/personal phone into a single phone field — work wins.
        phone = rec.pop("workPhone", "") or rec.pop("personalPhone", "")
        rec.pop("workPhone", None)
        rec.pop("personalPhone", None)
        if phone:
            rec["phone"] = phone

        out.append(rec)

    print(json.dumps(out, ensure_ascii=False, indent=2))
    print(f"# parsed {len(out)} employees from {rows_seen} rows", file=sys.stderr)


if __name__ == "__main__":
    main()
