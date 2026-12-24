export type Transaction = {
  version: number;
  chain_id: string;
  from: string;
  to: string;
  public_key: string;
  amount: number;
  fee: number;
  nonce: number;
  signature: string;
  hash: string;
};

export type History = {
  items: { transaction: Transaction; height: number; timestamp: number }[] | null;
  more: boolean;
};

export type ChainInfo = {
  chain_id: string;
  genesis_hash: string;
  height: number;
  hash: string;
  total_supply: number;
  min_fee: number;
  admin_address: string;
  peer_count: number;
  pending_count: number;
  tps: number;
  block_interval: number;
};

export type Block = {
  version: number;
  height: number;
  timestamp: number;
  previous_hash: string;
  transactions_root: string;
  state_root: string;
  validator: string;
  transactions: Transaction[] | null;
  signature: string;
  approvals: { validator: string; signature: string }[] | null;
  hash: string;
};

export class RpcError extends Error {
  constructor(public readonly code: number, message: string) {
    super(message);
  }
}

let sequence = 0;

export async function rpc<T>(
  method: string, params: Record<string, unknown> = {}, signal?: AbortSignal,
): Promise<T> {
  const id = ++sequence;
  const timeout = AbortSignal.timeout(10000);
  const response = await fetch("/rpc", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ jsonrpc: "2.0", method, params, id }),
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
  });
  if (!response.ok) throw new Error("RPC 接続エラー (" + response.status + ")");
  const body = await response.json();
  if (body?.jsonrpc !== "2.0" || body.id !== id) throw new Error("RPC 応答が一致しません");
  if (body.error) throw new RpcError(body.error.code, body.error.message);
  if (!("result" in body)) throw new Error("RPC 応答に結果がありません");
  return body.result as T;
}

// 最小単位の整数を分割し、浮動小数点への変換による丸めを避ける。
export function formatYBK(value: number) {
  if (!Number.isSafeInteger(value) || value < 0) throw new Error("金額が範囲外です");
  const digits = String(value).padStart(9, "0");
  const fraction = digits.slice(-8).replace(/0+$/, "");
  return Number(digits.slice(0, -8)).toLocaleString("ja-JP") + (fraction ? "." + fraction : "");
}
