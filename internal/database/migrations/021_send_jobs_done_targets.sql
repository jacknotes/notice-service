-- 渠道粒度重试：记录 job 中已成功发送的目标（渠道/邮件接收人），
-- 队列重试时跳过这些目标，避免向用户重复推送已成功渠道的通知。
-- 格式：JSON 数组，元素为 "c:<channel_id>"（IM 渠道整渠道成功）或
-- "e:<channel_id>:<address>"（邮件渠道单个接收地址成功）。
ALTER TABLE send_jobs
    ADD COLUMN done_targets TEXT NULL AFTER last_error;
