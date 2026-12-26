// Prints Pedro's tools as a Kei tool manifest (kei.tool-manifest/v4), from the same
// list Pi uses. The names match what internal/kei asks about.
import { readFileSync } from "node:fs";

const tools = JSON.parse(readFileSync(new URL("../pi/tools.json", import.meta.url), "utf8"));
console.log(JSON.stringify({
  schema: "kei.tool-manifest/v4",
  sync_mode: "merge", // leaves tools that others registered alone
  tools: tools.map(({ name, description }) => ({
    name: `auction.${name}`,
    description,
    service: "candy-auctioneer",
    source: "candy_auctioneer",
    operation_class: name.startsWith("read_") ? "read" : "write",
    route: { harness_executor: { executor: "candy-auctioneer", registration: `auction.${name}` } },
    enabled: true,
  })),
}, null, 2));
