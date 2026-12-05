CREATE TABLE logbook_clears (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  cleared_at TEXT NOT NULL,
  by_user_id TEXT NOT NULL,
  entries_n INTEGER NOT NULL,
  lines_n INTEGER NOT NULL,
  staff_n INTEGER NOT NULL)
