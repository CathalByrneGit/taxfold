#!/usr/bin/env python3
"""Scores a classifier on kinds.jsonl.

  python3 testdata/eval/run.py rules                  taxfold's keyword rules (bin/taxfold)
  python3 testdata/eval/run.py gguf MODEL.gguf        a chat model, on the CPU, via llama-server
  python3 testdata/eval/run.py decide MODEL.gguf      a decision model (Laya, Kev), via /v1/systemone
  python3 testdata/eval/run.py gguf MODEL.gguf --llama ~/llama.cpp/build/bin

A chat model answers each line with one letter, and the probability it gave
that letter is its confidence. Nothing leaves this computer.
"""
import csv, json, math, os, pathlib, socket, subprocess, sys, tempfile, time, urllib.request
here = pathlib.Path(__file__).resolve().parent
rows = [json.loads(l) for l in (here / "kinds.jsonl").read_text().splitlines()]
KINDS = {
 "transfer": "money moved between the person's own accounts",
 "spending": "ordinary purchases, bills and outgoings",
 "salary": "pay or pension from an employer",
 "interest": "deposit or savings interest received",
 "dividend_irish": "dividend from an Irish-resident company",
 "dividend_foreign": "dividend from a non-Irish company (not a fund)",
 "fund_distribution": "payout from a fund or ETF",
 "fee": "a bank or broker fee or charge",
 "refund": "a refund of an earlier payment",
 "sale_proceeds": "cash from selling shares or crypto",
 "other_income": "rent, freelance work or other earnings that may be taxable",
 "unknown": "cannot tell from this line; a person must decide",
}
names = list(KINDS)
letters = "ABCDEFGHIJKL"

def rules():
    exe = here.parents[1] / "bin" / "taxfold"
    with tempfile.TemporaryDirectory() as t:
        f = pathlib.Path(t) / "eval.csv"
        with open(f, "w", newline="") as h:
            w = csv.writer(h)
            w.writerow(["date", "description", "amount", "currency", "institution"])
            for r in rows:
                w.writerow(["2026-03-02", r["description"], r["amount"], "EUR", r["institution"]])
        subprocess.run([exe, "import", "--dir", t + "/p", f], check=True, capture_output=True)
        out = subprocess.run([exe, "records", "--dir", t + "/p", "--all", "--json"], check=True, capture_output=True, text=True)
        recs = json.loads(out.stdout)
        recs = recs["records"] if isinstance(recs, dict) else recs
        by = {x["description"]: x["kind"] for x in recs}
        missing = [r["description"] for r in rows if r["description"] not in by]
        if missing: sys.exit(f"{len(missing)} lines did not import, e.g. {missing[:3]}")
    return [(by[r["description"]], None) for r in rows]

def gguf(model, bindir, decide=False):
    s = socket.socket(); s.bind(("127.0.0.1", 0)); port = s.getsockname()[1]; s.close()
    env = {**os.environ, "LD_LIBRARY_PATH": bindir}
    p = subprocess.Popen([bindir + "/llama-server", "-m", model, "--host", "127.0.0.1", "--port", str(port), "-c", "4096", "-b", "2048", "-ub", "2048", "-np", "1", "--device", "none"], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    url = f"http://127.0.0.1:{port}"
    system = "You classify one line from an Irish bank or broker statement. Answer with the letter only.\n" + "\n".join(f"{l}. {n}: {KINDS[n]}" for l, n in zip(letters, names))
    res = []
    try:
        for _ in range(300):
            if p.poll() is not None: sys.exit("llama-server stopped while loading")
            try:
                if urllib.request.urlopen(url + "/health", timeout=2).status == 200: break
            except OSError: pass
            time.sleep(.3)
        for r in rows if decide else []:
            body = {"state": f'{r["institution"]} | {r["description"]} | {r["amount"]} EUR',
                    "questions": {"kind": {"type": "choice", "criteria": KINDS,
                        "instructions": "This is one line from an Irish bank or broker statement. Money in is positive, money out negative. What kind of line is it?"}}}
            req = urllib.request.Request(url + "/v1/systemone", json.dumps(body).encode(), {"Content-Type": "application/json"})
            try:
                a = json.load(urllib.request.urlopen(req, timeout=120))["answers"]["kind"]
            except urllib.error.HTTPError as e:
                sys.exit(f"/v1/systemone said {e.code}: {e.read()[:400].decode()}")
            res.append((a["choice"], a["probabilities"][a["choice"]]))
        for r in [] if decide else rows:
            body = {"messages": [{"role": "system", "content": system},
                    {"role": "user", "content": f'{r["institution"]} | {r["description"]} | {r["amount"]} EUR'}],
                    "temperature": 0, "max_tokens": 1, "logprobs": True, "top_logprobs": 20,
                    "grammar": "root ::= [A-L]", "chat_template_kwargs": {"enable_thinking": False}}
            req = urllib.request.Request(url + "/v1/chat/completions", json.dumps(body).encode(), {"Content-Type": "application/json"})
            c = json.load(urllib.request.urlopen(req, timeout=120))["choices"][0]
            letter = c["message"]["content"].strip()[:1]
            probs = {}
            for t in c["logprobs"]["content"][0]["top_logprobs"]:
                k = t["token"].strip()
                if len(k) == 1 and k in letters: probs[k] = probs.get(k, 0) + math.exp(t["logprob"])
            conf = probs.get(letter, 0) / sum(probs.values()) if probs else None
            res.append((names[letters.index(letter)], conf))
    finally:
        p.kill(); p.wait()
    return res

mode = sys.argv[1] if len(sys.argv) > 1 else ""
t0 = time.time()
if mode == "rules": got = rules()
elif mode in ("gguf", "decide") and len(sys.argv) > 2:
    b = sys.argv[sys.argv.index("--llama") + 1] if "--llama" in sys.argv else os.path.expanduser("~/llama.cpp/build/bin")
    got = gguf(sys.argv[2], os.path.expanduser(b), mode == "decide")
else: sys.exit(__doc__)
secs = time.time() - t0
n = len(rows)
right = sum(g == r["kind"] for r, (g, _) in zip(rows, got))
def part(d):
    xs = [(r, g) for r, (g, _) in zip(rows, got) if r["difficulty"] == d and r["kind"] != "unknown"]
    return f"{sum(g == r['kind'] for r, g in xs)}/{len(xs)}"
unk = [g for r, (g, _) in zip(rows, got) if r["kind"] == "unknown"]
print(f"correct            {right}/{n}  ({100*right/n:.0f}%)")
print(f"  easy lines       {part('easy')}")
print(f"  tricky lines     {part('tricky')}")
print(f"left unknowns be   {unk.count('unknown')}/{len(unk)}")
wrong = [(r, g, c) for r, (g, c) in zip(rows, got) if g != r["kind"] and g != "unknown"]
print(f"labelled wrongly   {len(wrong)}")
if any(c is not None for _, c in got):
    sure = [(r, g, c) for r, (g, c) in zip(rows, got) if c is not None and c >= .9 and g != "unknown"]
    bad = [x for x in sure if x[1] != x[0]["kind"]]
    print(f"over 90% confident {len(sure)}, of which WRONG {len(bad)}")
    for r, g, c in sorted(bad, key=lambda x: -x[2])[:8]:
        print(f"    {c:4.0%}  {r['description'][:48]:48}  said {g}, is {r['kind']}")
print(f"time               {secs:.0f}s  ({secs/n:.1f}s a line)")
