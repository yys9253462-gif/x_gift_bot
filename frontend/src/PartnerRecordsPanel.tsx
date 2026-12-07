import { useCallback, useEffect, useState } from "react";
import {
  Alert,
  Chip,
  MenuItem,
  Paper,
  Stack,
  TextField,
  Typography,
} from "@mui/material";
import FactCheckOutlined from "@mui/icons-material/FactCheckOutlined";
import { Panel } from "./Panel";
import { adminApi, formatTime } from "./adminApi";

// 开通记录：所有成功的 Premium 开通（后台手动赠送 + 商城 API 对接）都落库在
// partner_provisions 账本里，这个页面就是它的查询窗口。默认只看成功，
// 对账时可切到失败/待人工。

type ProvisionRecord = {
  order_id: string;
  username: string;
  months: number;
  status: string;
  message: string;
  source: string;
  created: number;
  updated: number;
};

type RecordsResp = {
  status: string;
  total: number;
  records: ProvisionRecord[];
};

const SOURCE_LABELS: Record<string, { label: string; color: "default" | "primary" }> = {
  "admin-gift": { label: "后台手动", color: "primary" },
  "shop-api": { label: "商城 API", color: "default" },
};

const FILTERS = [
  { value: "succeeded", label: "成功" },
  { value: "failed", label: "失败" },
  { value: "review", label: "待人工" },
  { value: "processing", label: "进行中" },
];

export function PartnerRecordsPanel() {
  const [status, setStatus] = useState("succeeded");
  const [data, setData] = useState<RecordsResp | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const d = await adminApi<RecordsResp>("/api/admin/partner/records?status=" + status);
      setData(d);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "读取开通记录失败。");
    }
  }, [status]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Panel
      id="partner-records"
      title="开通记录"
      icon={<FactCheckOutlined />}
      hint="每一笔成功开通都在此处留档：后台「立即赠送」与商城 API 对接的订单同账本查询，可按状态筛选对账。"
    >
      {error && (
        <Alert severity="error" sx={{ mb: 2 }} onClose={() => setError("")}>
          {error}
        </Alert>
      )}

      <Stack direction="row" spacing={1.5} alignItems="center" sx={{ mb: 2, flexWrap: "wrap" }}>
        <TextField
          select
          size="small"
          label="状态"
          value={status}
          onChange={(e) => setStatus(e.target.value)}
          sx={{ minWidth: 140 }}
        >
          {FILTERS.map((f) => (
            <MenuItem key={f.value} value={f.value}>
              {f.label}
            </MenuItem>
          ))}
        </TextField>
        {data && <Chip size="small" variant="outlined" label={"共 " + data.total + " 条"} />}
      </Stack>

      {(data?.records ?? []).length === 0 ? (
        <Paper variant="outlined" sx={{ p: 3, textAlign: "center" }}>
          <Typography variant="body2" color="text.secondary">
            该状态下还没有记录。
          </Typography>
        </Paper>
      ) : (
        <Stack spacing={1}>
          {(data?.records ?? []).map((r) => {
            const src = SOURCE_LABELS[r.source] ?? { label: r.source, color: "default" as const };
            return (
              <Paper key={r.order_id} variant="outlined" sx={{ p: 1.5 }}>
                <Stack direction="row" spacing={1} alignItems="center" sx={{ flexWrap: "wrap", rowGap: 0.5 }}>
                  <Chip size="small" color={src.color} variant="outlined" label={src.label} />
                  <Typography variant="body2" sx={{ fontWeight: 650 }}>
                    @{r.username}
                  </Typography>
                  <Chip size="small" variant="outlined" label={`${r.months} 个月`} />
                  <Typography variant="caption" color="text.secondary" sx={{ fontFamily: "monospace" }}>
                    {r.order_id}
                  </Typography>
                  <Typography variant="caption" color="text.secondary" sx={{ ml: "auto" }}>
                    {formatTime(r.created)}
                  </Typography>
                </Stack>
                {r.message && (
                  <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.5 }}>
                    {r.message}
                  </Typography>
                )}
              </Paper>
            );
          })}
        </Stack>
      )}
    </Panel>
  );
}
