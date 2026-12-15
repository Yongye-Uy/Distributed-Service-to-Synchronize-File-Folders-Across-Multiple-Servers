CREATE UNIQUE INDEX accounts_username_case_insensitive ON accounts (lower(username));
