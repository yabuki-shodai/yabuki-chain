import { rpc, RpcError, type Block, type ChainInfo, type History, type Transaction } from "@/lib/rpc";

const pageSize = 10;

export async function load(view: string, id: string, page: number, signal: AbortSignal) {
  const offset = page * pageSize;
  const get = <T,>(method: string, params?: Record<string, unknown>) => rpc<T>(method, params, signal);
  const history = (address?: string, limit = pageSize) =>
    get<History>("getTransactions", { address, offset, limit });
  const byHeight = (height: number) => get<Block>("getBlockByHeight", { height });
  const byHash = (hash: string) => get<Block>("getBlockByHash", { hash });
  const missing = () => new RpcError(-32004, "該当するデータがありません");

  if (view === "address") {
    if (!/^ybk[a-f0-9]{64}$/.test(id)) throw missing();
    const [balance, nonce, records] = await Promise.all([
      get<number>("getBalance", { address: id }), get<number>("getNonce", { address: id }), history(id),
    ]);
    return { kind: "address", balance, nonce, records, id } as const;
  }
  if (view === "block") {
    if (/^\d{1,16}$/.test(id) && Number.isSafeInteger(+id)) {
      return { kind: "block", block: await byHeight(+id) } as const;
    }
    if (!/^[a-f0-9]{64}$/.test(id)) throw missing();
    return { kind: "block", block: await byHash(id) } as const;
  }
  if (view === "transaction" || view === "lookup") {
    if (!/^[a-f0-9]{64}$/.test(id)) throw missing();
    try {
      return { kind: "transaction", tx: await get<Transaction>("getTransaction", { hash: id }) } as const;
    } catch (error) {
      if (view !== "lookup" || !(error instanceof RpcError) || error.code !== -32004) throw error;
      return { kind: "block", block: await byHash(id) } as const;
    }
  }
  if (view === "transactions") return { kind: "transactions", records: await history() } as const;

  const info = await get<ChainInfo>("getChainInfo");
  const validators = await get<string[]>("getValidators");
  if (view === "validators") {
    const peers = await get<string[]>("getPeers");
    return { kind: "validators", validators, peers, info } as const;
  }
  const count = view === "blocks" ? pageSize : 13;
  const top = info.height - offset;
  const blocks: Block[] = [];
  // ほかの閲覧者とウォレットの通信枠も残す。
  for (let i = 0; i < Math.min(count, top + 1); i += 4) {
    const size = Math.min(4, count - i, top + 1 - i);
    blocks.push(...await Promise.all(Array.from({ length: size }, (_, n) => byHeight(top - i - n))));
  }
  if (view === "blocks") return { kind: "blocks", blocks, more: top >= count, validators } as const;
  const records = await history(undefined, 5);
  return { kind: "home", blocks, validators, info, records } as const;
}

export type ScanData = Awaited<ReturnType<typeof load>>;
