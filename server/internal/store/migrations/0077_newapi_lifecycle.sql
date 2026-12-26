-- A durable per-employee outbox. Keep the remote ownership marker after unbinding.
-- The employee machine password is encrypted and only needed until the first key is bound.
CREATE TABLE newapi_lifecycle (
  provider_id       BIGINT NOT NULL,
  user_id           BIGINT NOT NULL,
  base_url          VARBINARY(2048) NOT NULL,
  ownership_marker  VARBINARY(20) NOT NULL,
  password_enc      VARBINARY(4096) NULL,
  new_api_user_id   BIGINT NOT NULL DEFAULT 0,
  last_token_id     BIGINT NOT NULL DEFAULT 0,
  state             VARCHAR(16) NOT NULL,
  attempts          INT NOT NULL DEFAULT 0,
  last_error        VARCHAR(64) NOT NULL DEFAULT '',
  next_at           DATETIME(3) NOT NULL,
  lease_id          VARCHAR(64) NOT NULL DEFAULT '',
  lease_until       DATETIME(3) NULL,
  updated_at        DATETIME(3) NOT NULL,
  PRIMARY KEY (provider_id, user_id),
  UNIQUE KEY uk_newapi_ownership (ownership_marker),
  KEY idx_newapi_outbox (provider_id, state, next_at),
  KEY idx_newapi_exit (user_id)
);
