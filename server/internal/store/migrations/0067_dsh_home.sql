-- Explicit employee referrals. A retry of the same action must never create a second lead.
CREATE TABLE dsh_home_referrals (
  id BIGINT NOT NULL AUTO_INCREMENT,
  user_id BIGINT NOT NULL,
  request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  crm_asset_id BIGINT NOT NULL DEFAULT 0,
  base_id BIGINT NOT NULL DEFAULT 0,
  question TEXT NOT NULL,
  created_at DATETIME(3) NOT NULL,
  read_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_dsh_home_request (user_id, request_id),
  KEY idx_dsh_home_inbox (crm_asset_id, read_at, id),
  KEY idx_dsh_home_gap (base_id, created_at)
);
