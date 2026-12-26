// Pi extension: every button of the host's phone as one typed tool. The app decides
// what each may do; in a terminal only the two that read are here.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { readFileSync } from "node:fs";
import { Auction, brief } from "./auction.ts";
import { Turn } from "./turn.ts";

type Tool = { name: string; description: string; parameters: any };

const file = (name: string) => readFileSync(new URL(name, import.meta.url), "utf8");
const words = (content: any): string => typeof content === "string" ? content : content.filter((c: any) => c.type === "text").map((c: any) => c.text).join("\n");

export default function (pi: ExtensionAPI) {
  // Set by the auction app when it runs Pi as Pedro; absent when the host types in a terminal.
  const token = process.env.PEDRO_TOKEN;
  const auction = new Auction(process.env.AUCTION_URL ?? "http://127.0.0.1:8080", token);
  const tools: Tool[] = JSON.parse(file("./tools.json"));
  // In a terminal Pi only looks. evals/pi/run.mjs scores all the tools on throwaway auctions.
  const looksOnly = !token && !process.env.PI_EVAL;
  const prompt = looksOnly ? file("./look.md") : file("./prompt.md") + (token ? file("./pedro.md") : "");
  const turn = new Turn();
  // The app's own requests, when Pedro runs the auction, start with this word. They
  // carry every fact he may use, so the state stays out and the prompt stays short.
  const MOMENT = "MOMENT: ";
  const auctioneer = token ? file("./auctioneer.md") : "";
  const auctioneerTools = ["start", "payout", "continue"];

  const model = process.env.MODEL_NAME!;
  pi.registerProvider("auction", {
    baseUrl: process.env.MODEL_URL!,
    apiKey: "none",
    api: "openai-completions",
    models: [{
      id: model, name: model, reasoning: true, input: ["text"],
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
      contextWindow: 128000, maxTokens: 1500,
      thinkingLevelMap: { off: "none" }, // without it "off" would only leave the setting out
      compat: { supportsReasoningEffort: true, supportsDeveloperRole: false, supportsStore: false, maxTokensField: "max_tokens" },
    }],
  });

  const look = async () => {
    try { return brief(await auction.state()); } catch (err) { return `unavailable (${(err as Error).message})`; }
  };
  const answer = (text: string) => ({ content: [{ type: "text" as const, text }], details: {} });

  // act carries out one tool call and says how it went; a refusal is thrown.
  const act = async (tool: Tool, params: any): Promise<string> => {
    if (tool.name === "read_state") return brief(await auction.state(tool.name));
    if (tool.name === "read_report") return auction.report(params.name);
    const objection = turn.objection(params);
    if (objection) { turn.refused(); throw new Error(objection); }
    const command = { action: tool.name, ...params };
    for (const key of ["player", "from"]) if (command[key]) command[key] = command[key].trim().toLowerCase();
    let reply;
    try {
      reply = await auction.act(command);
    } catch (err) {
      turn.refused();
      throw new Error(`The auction app did not confirm (${(err as Error).message}). It may or may not have worked. Do not repeat it; tell the host to check the screen.`);
    }
    if (reply.code === "needs_tap") { turn.refused(); return `Not done yet. ${reply.message}. Call no more tools; tell the host to tap Yes on the phone.`; }
    if (!reply.ok) { turn.refused(); throw new Error(reply.message ?? "The auction app refused."); }
    if (token) return `Done: ${tool.name}.`; // Pedro stops here, so nobody reads the state
    return `Done: ${tool.name}. Unless the host's message also asked for another action, call no more tools and tell the host. The state is for your answer, not a to-do list: ${await look()}`;
  };

  for (const tool of tools) {
    if (looksOnly && !tool.name.startsWith("read_")) continue;
    pi.registerTool({
      name: tool.name,
      label: tool.name,
      description: tool.description,
      parameters: tool.parameters,
      executionMode: "sequential",
      async execute(id, params: any) {
        // Pedro stops after an action: the app tells the phone what happened, and
        // no follow-up can slip in.
        if (token && !tool.name.startsWith("read_")) {
          const text = await act(tool, params).catch((err) => `Refused. ${err.message}`);
          return { ...answer(text), terminate: true };
        }
        return answer(await act(tool, params));
      },
    });
  }

  // The host's words count from the moment the model sees them.
  pi.on("message_start", (event) => {
    if (event.message.role === "user") turn.hostSaid(words(event.message.content));
  });
  // Pedro starts fresh each time: earlier requests must not leak into this one.
  if (token) pi.on("context", (event) => {
    const last = event.messages.findLastIndex((m: any) => m.role === "user");
    return { messages: event.messages.slice(Math.max(0, last)) };
  });
  pi.on("before_agent_start", async (event) => {
    if (token) {
      const show = event.prompt.startsWith(MOMENT);
      pi.setActiveTools(show ? auctioneerTools : tools.map((t) => t.name));
      if (show) return { systemPrompt: auctioneer };
    }
    return { systemPrompt: `${prompt}\nState when the host wrote this message:\n${await look()}\n` };
  });
  pi.on("user_bash", () => ({
    result: { output: "Shell commands are off in the auction session.", exitCode: 1, cancelled: false, truncated: false },
  }));
}
