-- 只记录从停用恢复到启用的时间。资料、语言及额度变更不能遮蔽先到的离职事件。
ALTER TABLE users ADD COLUMN reenabled_at DATETIME(3) NULL;
