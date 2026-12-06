import { get } from "./api";

/** A term taxfold explains (internal/juris/ie/glossary.go). */
export interface Term {
  id: string;
  term: string;
  match: string[];
  text: string;
  source: string;
}

/** A piece of text, with the term it names if any. */
export interface Segment {
  text: string;
  term?: Term;
}

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const isAcronym = (s: string) => s === s.toUpperCase() && /[A-Z]/.test(s);

/**
 * segment splits text into plain runs and term mentions. Longer spellings
 * win (so "deemed disposal" before "disposal"); a spelling in capitals
 * matches only in capitals; each term is marked once per text, the first
 * time, so a sentence is not a row of underlines.
 */
export function segment(text: string, terms: Term[]): Segment[] {
  if (!text || terms.length === 0) return [{ text }];
  const spellings = terms.flatMap((t) => t.match.map((m) => ({ m, t }))).sort((a, b) => b.m.length - a.m.length);
  const byKey = new Map<string, Term>();
  const parts: string[] = [];
  for (const { m, t } of spellings) {
    byKey.set(isAcronym(m) ? m : m.toLowerCase(), t);
    const body = isAcronym(m) ? escape(m) : escape(m).replace(/[a-z]/gi, (c) => `[${c.toLowerCase()}${c.toUpperCase()}]`);
    parts.push(body);
  }
  // Word boundaries that also hold next to digits and hyphens ("4-week").
  const re = new RegExp(`(?<![\\p{L}\\p{N}-])(?:${parts.join("|")})(?![\\p{L}\\p{N}])`, "gu");
  const out: Segment[] = [];
  const seen = new Set<string>();
  let last = 0;
  for (const hit of text.matchAll(re)) {
    const word = hit[0];
    const term = byKey.get(word) ?? byKey.get(word.toLowerCase());
    if (!term || seen.has(term.id)) continue;
    seen.add(term.id);
    if (hit.index > last) out.push({ text: text.slice(last, hit.index) });
    out.push({ text: word, term });
    last = hit.index + word.length;
  }
  if (last < text.length) out.push({ text: text.slice(last) });
  return out;
}

let loaded: Promise<Term[]> | null = null;

/** glossary loads the terms once per page load. */
export function glossary(): Promise<Term[]> {
  loaded ??= get<{ terms: Term[] }>("/api/glossary")
    .then((r) => r.terms)
    .catch(() => {
      loaded = null;
      return [];
    });
  return loaded;
}
