export type ImportedOutbound = {
  type: string; tag: string; server: string; server_port: string;
  username?: string; password?: string; method?: string; uuid?: string;
  security?: string; sni?: string; flow?: string; network?: string;
  ws_path?: string; tls?: boolean; raw?: string;
};

function decodeB64(value: string): string {
  const normalized = value.replace(/-/g, "+").replace(/_/g, "/");
  const padded = normalized + "=".repeat((4 - normalized.length % 4) % 4);
  const bytes = Uint8Array.from(atob(padded), (c) => c.charCodeAt(0));
  return new TextDecoder().decode(bytes);
}

function subscriptionLines(value: string): string[] {
  let text = value.trim();
  if (!text.includes("://") && /^[A-Za-z0-9+/_=\r\n-]+$/.test(text)) {
    try {
      const decoded = decodeB64(text.replace(/\s/g, ""));
      if (decoded.includes("://")) text = decoded;
    } catch { /* not base64; keep the original text */ }
  }
  return text.split(/[\r\n]+/).map((line) => line.trim()).filter(Boolean);
}

function safeTag(value: string, fallback: string): string {
  const tag = value.trim().replace(/[^A-Za-z0-9_.:-]+/g, "-").replace(/^-+|-+$/g, "");
  return (tag || fallback).slice(0, 64);
}

function parseProxyURI(raw: string, index: number): ImportedOutbound {
  const source = raw.trim();
  const vmessPrefix = "vmess://";
  if (source.toLowerCase().startsWith(vmessPrefix)) {
    const item = JSON.parse(decodeB64(source.slice(vmessPrefix.length))) as Record<string, unknown>;
    const server = String(item.add ?? "");
    const port = String(item.port ?? "");
    const uuid = String(item.id ?? "");
    if (!server || !port || !uuid) throw new Error(`第 ${index} 条 VMess 缺少服务器、端口或 UUID。`);
    const network = String(item.net ?? "").toLowerCase();
    return {
      type: "vmess", tag: safeTag(String(item.ps ?? ""), `vmess-${index}`),
      server, server_port: port, uuid, sni: String(item.sni ?? item.host ?? ""),
      network: network === "ws" || network === "grpc" ? network : "",
      ws_path: String(item.path ?? ""), tls: String(item.tls ?? "") !== "",
    };
  }
  if (source.toLowerCase().startsWith("ss://")) {
    let body = source.slice(5);
    const hashAt = body.indexOf("#");
    const label = hashAt >= 0 ? decodeURIComponent(body.slice(hashAt + 1)) : "";
    if (hashAt >= 0) body = body.slice(0, hashAt);
    let authority = body;
    if (!body.includes("@")) {
      const decoded = decodeB64(body);
      const at = decoded.lastIndexOf("@");
      if (at < 0) throw new Error(`第 ${index} 条 Shadowsocks URI 格式无效。`);
      authority = decoded;
    }
    const at = authority.lastIndexOf("@");
    if (at < 0) throw new Error(`第 ${index} 条 Shadowsocks URI 格式无效。`);
    const credentials = authority.slice(0, at);
    const endpoint = new URL(`socks5://${authority.slice(at + 1)}`);
    if (endpoint.searchParams.has("plugin")) throw new Error(`第 ${index} 条 Shadowsocks 含 plugin 参数，请用原始 JSON 导入。`);
    let credentialText = credentials;
    try { credentialText = decodeB64(credentials); } catch { /* SIP002 plain user-info */ }
    const colon = credentialText.indexOf(":");
    if (colon < 1 || !endpoint.hostname || !endpoint.port) throw new Error(`第 ${index} 条 Shadowsocks URI 缺少 method/password/host/port。`);
    return {
      type: "shadowsocks", tag: safeTag(label, `ss-${index}`),
      server: endpoint.hostname.replace(/^\[|\]$/g, ""), server_port: endpoint.port,
      method: credentialText.slice(0, colon), password: credentialText.slice(colon + 1),
    };
  }

  let u: URL;
  try { u = new URL(source); } catch { throw new Error(`第 ${index} 条不是有效的代理 URI。`); }
  const scheme = u.protocol.slice(0, -1).toLowerCase();
  const server = u.hostname.replace(/^\[|\]$/g, "");
  const port = u.port || (scheme === "http" ? "80" : scheme === "https" ? "443" : "");
  const label = decodeURIComponent(u.hash.replace(/^#/, ""));
  const fallback = safeTag(server, `proxy-${index}`);
  const tag = safeTag(label, fallback);
  const username = decodeURIComponent(u.username);
  const password = decodeURIComponent(u.password);
  if (!server || !port) throw new Error(`第 ${index} 条缺少服务器或端口。`);

  if (["socks5", "socks5h", "socks"].includes(scheme))
    return { type: "socks", tag, server, server_port: port, username, password };
  if (scheme === "http" || scheme === "https")
    return { type: "http", tag, server, server_port: port, username, password, tls: scheme === "https" };
  const query = u.searchParams;
  const sni = query.get("sni") || query.get("peer") || "";
  if (scheme === "vless") {
    const security = query.get("security") || "tls";
    const flow = query.get("flow") || "";
    const network = query.get("type") === "ws" || query.get("type") === "grpc" ? query.get("type")! : "";
    const wsPath = query.get("path") || query.get("serviceName") || "";
    if (security === "reality") {
      const publicKey = query.get("pbk") || query.get("publicKey") || "";
      if (!publicKey) throw new Error(`第 ${index} 条 VLESS Reality 缺少 pbk 公钥参数。`);
      const config: Record<string, unknown> = {
        type: "vless", tag, server, server_port: Number(port), uuid: username,
        tls: { enabled: true, server_name: sni, reality: { enabled: true, public_key: publicKey, short_id: query.get("sid") || "" } },
      };
      if (flow) config.flow = flow;
      const fingerprint = query.get("fp") || "";
      if (fingerprint) (config.tls as Record<string, unknown>).utls = { enabled: true, fingerprint };
      if (network === "ws") config.transport = { type: "ws", path: wsPath || "/" };
      if (network === "grpc") config.transport = { type: "grpc", service_name: wsPath };
      return { type: "vless", tag, server, server_port: port, uuid: username, security, sni, flow, network, ws_path: wsPath, raw: JSON.stringify(config) };
    }
    return { type: "vless", tag, server, server_port: port, uuid: username, sni, security, flow, network, ws_path: wsPath };
  }
  if (scheme === "trojan")
    return { type: "trojan", tag, server, server_port: port, password: password || username, sni: sni || server };
  if (scheme === "hysteria2" || scheme === "hy2") {
    const secret = password || username;
    const obfs = query.get("obfs") || "";
    if (obfs) {
      const config: Record<string, unknown> = {
        type: "hysteria2", tag, server, server_port: Number(port), password: secret,
        tls: { enabled: true, server_name: sni || server },
        obfs: { type: obfs, password: query.get("obfs-password") || "" },
      };
      return { type: "hysteria2", tag, server, server_port: port, password: secret, sni: sni || server, raw: JSON.stringify(config) };
    }
    return { type: "hysteria2", tag, server, server_port: port, password: secret, sni: sni || server };
  }
  if (scheme === "anytls")
    return { type: "anytls", tag, server, server_port: port, password: password || username, sni: sni || server };
  throw new Error(`第 ${index} 条协议「${scheme}」暂不支持。`);
}

export function parseOutboundURIs(input: string): ImportedOutbound[] {
  const lines = subscriptionLines(input);
  if (!lines.length) throw new Error("请粘贴代理 URI 或订阅内容。");
  if (lines.length > 128) throw new Error("一次最多导入 128 个节点。");
  return lines.map((line, index) => parseProxyURI(line, index + 1));
}
