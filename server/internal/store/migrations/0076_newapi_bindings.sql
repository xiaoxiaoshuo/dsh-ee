-- New API 的用户名固定由十进制 user_id 生成。上游 ID、令牌 ID 仅在各自供应商内唯一。
-- 完整地址按字节比较，路径大小写也属于凭据的使用范围。
CREATE TABLE newapi_bindings (
  provider_id     BIGINT          NOT NULL,
  user_id         BIGINT          NOT NULL,
  new_api_user_id BIGINT          NOT NULL,
  token_id        BIGINT          NOT NULL,
  base_url        VARBINARY(2048) NOT NULL,
  key_enc         VARBINARY(4096) NOT NULL,
  updated_at      DATETIME(3)     NOT NULL,
  PRIMARY KEY (provider_id, user_id),
  UNIQUE KEY uk_newapi_user (provider_id, new_api_user_id),
  UNIQUE KEY uk_newapi_token (provider_id, token_id),
  KEY idx_newapi_employee (user_id)
);
