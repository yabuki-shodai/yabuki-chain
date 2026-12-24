import type { NextConfig } from "next";

const config: NextConfig = {
  devIndicators: false,
  async rewrites() {
    return [{ source: "/rpc", destination: process.env.YABUKI_RPC_URL ?? "http://127.0.0.1:8545/rpc" }];
  },
};

export default config;
