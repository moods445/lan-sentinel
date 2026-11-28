package release

// PublicKey 是 Agent 发布清单验签公钥（base64，32 字节 Ed25519）。
// 私钥由 cmd/agentsign keygen 生成后只放 CI Secret（AGENT_SIGNING_KEY），不入库。
// 轮换密钥时替换此常量并重新发版即可；旧 Agent 只认旧公钥，需先升级到携带新公钥的版本。
var PublicKey = "adGu/X96XSgqvHUqPdYys8d5BTQmkP3VLah8wTK1+m4="
