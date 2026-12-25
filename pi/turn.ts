// What Pi may do in one turn, judged by the host's own words. These checks only
// ever stop an action; the auction app still decides whether one is allowed.

const UNITS = ["zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"];
const TENS = ["", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"];

// amountsIn lists the numbers in a message, as digits or as words up to 999.
export function amountsIn(text: string): Set<number> {
  const found = new Set<number>();
  let value = 0;
  let last = ""; // the kind of number word before this one
  const close = () => { if (last) found.add(value); value = 0; last = ""; };
  for (const word of text.toLowerCase().replace(/(\d),(?=\d{3}\b)/g, "$1").match(/\d+(?:\.\d+)?|[a-z]+/g) ?? []) {
    const unit = UNITS.indexOf(word), ten = TENS.indexOf(word);
    if (/^\d/.test(word)) { close(); found.add(Number(word)); }
    else if (word === "hundred") { if (last !== "unit") close(); value = (value || 1) * 100; last = "hundred"; }
    else if (ten > 1) { if (last !== "hundred") close(); value += ten * 10; last = "ten"; }
    else if (unit >= 0) { if (last !== "hundred" && !(last === "ten" && unit > 0 && unit < 10)) close(); value += unit; last = "unit"; }
    else if (!(word === "and" && last === "hundred")) close();
  }
  close();
  return found;
}

export function asksOverride(text: string): boolean {
  const t = text.toLowerCase().replace(/[’']/g, "");
  return /\boverride\b/.test(t) && !/\b(dont|do not|no|not|never|without)\b[^.!?,;]*\boverride\b/.test(t);
}

export class Turn {
  #said = "";
  #refused = false;

  hostSaid(text: string) {
    this.#said = text;
    this.#refused = false;
  }

  refused() { this.#refused = true; }

  // objection says why an action must not be sent, or returns undefined.
  objection(args: { amount?: number; override?: boolean }): string | undefined {
    if (this.#refused) return "Not sent: an earlier action in this turn failed. Tell the host and wait.";
    if (args.override && !asksOverride(this.#said)) return "Not sent: the host did not ask for an override in this message. Ask the host.";
    if (args.amount !== undefined && !amountsIn(this.#said).has(args.amount)) return "Not sent: the host did not say that amount in this message. Ask the host for the amount.";
    return undefined;
  }
}
