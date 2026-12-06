import { describe, expect, test } from "bun:test";
import { segment, type Term } from "./glossary";

const t = (id: string, ...match: string[]): Term => ({ id, term: id, match, text: "", source: "https://example.invalid/" });
const terms = [t("cgt", "CGT", "capital gains tax"), t("disposal", "disposal", "disposals"), t("deemed", "deemed disposal"), t("fourweek", "4-week rule"), t("form11", "Form 11"), t("usc", "USC")];
const marked = (s: string) => segment(s, terms).map((x) => (x.term ? `[${x.text}]` : x.text)).join("");

describe("glossary segments", () => {
  test("the longest spelling wins", () => {
    expect(marked("A deemed disposal is not a disposal you made.")).toBe("A [deemed disposal] is not a [disposal] you made.");
  });
  test("each term once, case kept", () => {
    expect(marked("Capital gains tax: CGT on every disposal and disposals")).toBe("[Capital gains tax]: CGT on every [disposal] and disposals");
  });
  test("acronyms match only in capitals and only as words", () => {
    expect(marked("usc is not USC, nor USCX")).toBe("usc is not [USC], nor USCX");
  });
  test("numbers and hyphens are part of the term", () => {
    expect(marked("Form 110 vs Form 11; the 4-week rule applies")).toBe("Form 110 vs [Form 11]; the [4-week rule] applies");
  });
  test("text without terms is one segment", () => {
    expect(segment("nothing here", terms)).toEqual([{ text: "nothing here" }]);
    expect(segment("CGT", [])).toEqual([{ text: "CGT" }]);
  });
});
