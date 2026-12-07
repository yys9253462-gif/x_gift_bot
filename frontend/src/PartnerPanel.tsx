import { useCallback, useEffect, useState } from "react";
import {
  Alert,
  Box,
  Button,
  Chip,
  Paper,
  Stack,
  TextField,
  Typography,
} from "@mui/material";
import VpnKeyOutlined from "@mui/icons-material/VpnKeyOutlined";
import RefreshRounded from "@mui/icons-material/RefreshRounded";
import ContentCopyOutlined from "@mui/icons-material/ContentCopyOutlined";
import { Panel } from "./Panel";
import { adminApi, formatTime } from "./adminApi";

// API 对接面板：把 partner 接口的钥匙、文档与调用记录收到一个页面里。
// 存在的理由：下一个商城来对接时，运营原来只能去翻代码/截图问人——
// 现在后台自己就是文档源（端点清单由后端 single source 下发）。

type Endpoint = {
  id: string;
  method: string;
  path: string;
  purpose: string;
  auth: boolean;
  body?: Record<string, unknown>;
  query?: string;
};

type Overview = {
  configured: boolean;
  key_tail: string;
  base_url: string;
  auth: string;
  plans: number[];
  endpoints: Endpoint[];
  stats: { total: number; succeeded: number; failed: number; processing: number; review: number };
  recent: Array<{
    order_id: string;
    username: string;
    months: number;
    status: string;
    message: string;
    progress: number;
    created: number;
    updated: number;
  }>;
};

const STATUS_LABELS: Record<string, { label: string; color: "default" | "success" | "error" | "warning" | "primary" }> = {
  processing: { label: "开通中", color: "primary" },
  succeeded: { label: "已成功", color: "success" },
  failed: { label: "失败", color: "error" },
  review: { label: "待人工", color: "warning" },
};

export function PartnerPanel() {
  const [data, setData] = useState<Overview | null>(null);
  const [error, setError] = useState("");
  const [rotating, setRotating] = useState(false);
  // 轮换出来的明文只存在这一处 state：刷新/切页即消失，逼运营当场复制。
  const [freshKey, setFreshKey] = useState("");
  const [copied, setCopied] = useState(false);

  const load = useCallback(async () => {
    try {
      const d = await adminApi<Overview>("/api/admin/partner/overview");
      setData(d);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "读取对接信息失败。");
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const rotate = async () => {
    if (rotating) return;
    setRotating(true);
    setCopied(false);
    try {
      const r = await adminApi<{ key: string; tail: string }>("/api/admin/settings/partner/rotate", {});
      setFreshKey(r.key);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "轮换密钥失败。");
    } finally {
      setRotating(false);
    }
  };

  const copyFresh = async () => {
    if (!freshKey) return;
    try {
      await navigator.clipboard.writeText(freshKey);
      setCopied(true);
    } catch {
      setError("复制失败，请手动选择复制。");
    }
  };

  const curlExample = (ep: Endpoint, key: string) => {
    const base = data?.base_url ?? "https://xg.teyir.com";
    const url = ep.query ? `${base}${ep.path}?${ep.query}=<订单号>` : base + ep.path;
    const lines = [`curl -X ${ep.method} '${url}'`];
    lines.push("  -H 'Authorization: Bearer " + key + "'");
    if (ep.method === "POST") {
      lines.push("  -H 'Content-Type: application/json'");
      lines.push("  -d '" + JSON.stringify(ep.body ?? {}) + "'");
    }
    return lines.join(" \\\n  ");
  };

  return (
    <Panel
      id="partner"
      title="API 对接"
      icon={<VpnKeyOutlined />}
      hint="把 X Premium 开通能力对给其它商城。密钥、接口文档与调用记录都在这里；新商城凭 base_url + 密钥即可接入。"
    >
      {error && (
        <Alert severity="error" sx={{ mb: 2 }} onClose={() => setError("")}>
          {error}
        </Alert>
      )}

      {/* 凭据卡 */}
      <Paper variant="outlined" sx={{ p: 2, mb: 2 }}>
        <Stack direction="row" alignItems="center" spacing={1.5} sx={{ mb: 1.5, flexWrap: "wrap" }}>
          <Typography sx={{ fontWeight: 700, fontSize: 15 }}>对接密钥</Typography>
          {data?.configured ? (
            <Chip size="small" color="success" variant="outlined" label={"已配置 · 尾号 " + (data.key_tail || "??")} />
          ) : (
            <Chip size="small" color="warning" variant="outlined" label="尚未配置" />
          )}
          <Button
            size="small"
            variant="outlined"
            color="warning"
            startIcon={<RefreshRounded />}
            disabled={rotating}
            onClick={() => void rotate()}
            sx={{ ml: "auto" }}
          >
            {rotating ? "正在生成…" : data?.configured ? "轮换密钥" : "生成密钥"}
          </Button>
        </Stack>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
          轮换会立刻让旧密钥失效，正在轮询开通进度的商城会短暂 401。建议先和新商城约定时间，或先生成备用、切换后再轮换。
        </Typography>
        {freshKey && (
          <Alert
            severity="warning"
            sx={{ mb: 1 }}
            action={
              <Button size="small" startIcon={<ContentCopyOutlined />} onClick={() => void copyFresh()}>
                {copied ? "已复制" : "复制"}
              </Button>
            }
          >
            <Typography variant="body2" sx={{ fontWeight: 650, mb: 0.5 }}>
              新密钥只显示这一次，刷新即消失，请立即复制交给对接方：
            </Typography>
            <TextField
              fullWidth
              size="small"
              value={freshKey}
              slotProps={{ input: { readOnly: true } }}
              onFocus={(e) => e.target.select()}
              sx={{ fontFamily: "monospace" }}
            />
          </Alert>
        )}
      </Paper>

      {/* 对接方式 */}
      <Paper variant="outlined" sx={{ p: 2, mb: 2 }}>
        <Typography sx={{ fontWeight: 700, fontSize: 15, mb: 1 }}>对接方式</Typography>
        <Stack spacing={1}>
          <Typography variant="body2">
            站点地址（base_url）：<b>{data?.base_url ?? "…"}</b>
          </Typography>
          <Typography variant="body2">
            认证方式：每个请求带请求头 <code>{data?.auth ?? "Authorization: Bearer <partner key>"}</code>
          </Typography>
          <Typography variant="body2">支持时长：{(data?.plans ?? [3, 6]).join(" / ")} 个月</Typography>
          <Typography variant="body2" color="text.secondary">
            幂等约定：<code>order_id</code> 是幂等锚点——同一订单号重复请求开通/发码都返回首次结果，不会重复扣款或重复发码。
          </Typography>
        </Stack>
      </Paper>

      {/* 接口文档 */}
      <Paper variant="outlined" sx={{ p: 2, mb: 2 }}>
        <Typography sx={{ fontWeight: 700, fontSize: 15, mb: 0.5 }}>接口清单</Typography>
        <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1.5 }}>
          这份清单由服务端下发，与线上路由一致；把下面示例里的 &lt;partner key&gt; 换成真实密钥即可调用。
        </Typography>
        <Stack spacing={2}>
          {(data?.endpoints ?? []).map((ep) => (
            <Box key={ep.id} sx={{ p: 1.5, bgcolor: "action.hover", borderRadius: 1 }}>
              <Stack direction="row" spacing={1} alignItems="center" sx={{ mb: 0.75, flexWrap: "wrap" }}>
                <Chip size="small" label={ep.method} color={ep.method === "GET" ? "default" : "primary"} sx={{ fontFamily: "monospace", fontSize: 11 }} />
                <Typography variant="body2" sx={{ fontFamily: "monospace", fontSize: 12.5 }}>
                  {ep.path}
                </Typography>
                {ep.query && (
                  <Typography variant="caption" color="text.secondary">
                    ?{ep.query}=&lt;商城订单号&gt;
                  </Typography>
                )}
              </Stack>
              <Typography variant="body2" sx={{ mb: 1 }}>
                {ep.purpose}
              </Typography>
              <TextField
                fullWidth
                multiline
                size="small"
                value={curlExample(ep, "<partner key>")}
                slotProps={{ input: { readOnly: true } }}
                onFocus={(e) => e.target.select()}
                sx={{ "& textarea": { fontFamily: "monospace", fontSize: 11.5 } }}
              />
            </Box>
          ))}
        </Stack>
      </Paper>

      {/* 调用记录 */}
      <Paper variant="outlined" sx={{ p: 2 }}>
        <Stack direction="row" alignItems="center" spacing={1.5} sx={{ mb: 1.5, flexWrap: "wrap" }}>
          <Typography sx={{ fontWeight: 700, fontSize: 15 }}>开通记录</Typography>
          {data?.stats && (
            <>
              <Chip size="small" variant="outlined" label={"共 " + data.stats.total} />
              <Chip size="small" color="success" variant="outlined" label={"成功 " + data.stats.succeeded} />
              <Chip size="small" color="error" variant="outlined" label={"失败 " + data.stats.failed} />
              <Chip size="small" color="primary" variant="outlined" label={"进行中 " + data.stats.processing} />
              <Chip size="small" color="warning" variant="outlined" label={"待人工 " + data.stats.review} />
            </>
          )}
        </Stack>
        {(data?.recent ?? []).length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            还没有商城通过 API 发起开通。订单进来后这里会显示最近 20 条。
          </Typography>
        ) : (
          <Stack spacing={0.75}>
            {(data?.recent ?? []).map((r) => {
              const st = STATUS_LABELS[r.status] ?? { label: r.status, color: "default" as const };
              return (
                <Box key={r.order_id} sx={{ p: 1.25, border: 1, borderColor: "divider", borderRadius: 1 }}>
                  <Stack direction="row" spacing={1} alignItems="center" sx={{ flexWrap: "wrap", rowGap: 0.5 }}>
                    <Typography variant="body2" sx={{ fontFamily: "monospace", fontSize: 12.5 }}>
                      {r.order_id}
                    </Typography>
                    <Chip size="small" variant="outlined" label={`@${r.username} · ${r.months} 个月`} />
                    <Chip size="small" color={st.color} label={st.label} />
                    <Typography variant="caption" color="text.secondary" sx={{ ml: "auto" }}>
                      {formatTime(r.created)}
                    </Typography>
                  </Stack>
                  {r.message && (
                    <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.5 }}>
                      {r.message}
                    </Typography>
                  )}
                </Box>
              );
            })}
          </Stack>
        )}
      </Paper>
    </Panel>
  );
}
