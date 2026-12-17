/** Audio languages offered by the editor: ISO 639-2 codes, the ones a DVB/IPTV headend meets most. */

/** As an output language: announce none (the agent removes the ISO 639 descriptor). */
export const LANG_NONE = "none";

/** Codes offered in the lists, in the order shown. */
export const COMMON_LANGUAGES = [
  "spa", "eng", "por", "fra", "deu", "ita", "cat", "glg", "eus", "nld", "rus", "ara", "zho", "jpn", "kor", "hin", "pol", "tur", "ell", "heb", "swe", "qaa", "mul", "und",
] as const;

/** Spanish names, with the bibliographic variants (ger, fre…) that some sources use. */
const NAMES: Record<string, string> = {
  spa: "Español", esl: "Español",
  eng: "Inglés",
  por: "Portugués",
  fra: "Francés", fre: "Francés",
  deu: "Alemán", ger: "Alemán",
  ita: "Italiano",
  cat: "Catalán",
  glg: "Gallego",
  eus: "Euskera", baq: "Euskera",
  nld: "Neerlandés", dut: "Neerlandés",
  rus: "Ruso",
  ara: "Árabe",
  zho: "Chino", chi: "Chino",
  jpn: "Japonés",
  kor: "Coreano",
  hin: "Hindi",
  pol: "Polaco",
  tur: "Turco",
  ell: "Griego", gre: "Griego",
  heb: "Hebreo",
  swe: "Sueco",
  qaa: "Versión original",
  mul: "Varios idiomas",
  und: "Indeterminado",
  zxx: "Sin contenido lingüístico",
};

/** "Español (spa)", or just the code when it has no name here. */
export function languageLabel(code: string): string {
  const c = code.toLowerCase();
  const name = NAMES[c];
  return name ? `${name} (${c})` : c;
}

/** A 3-letter code as the agent accepts it, lowercase. */
export const isLanguageCode = (s: string): boolean => /^[a-z]{3}$/.test(s);

/** What the agent accepts as an output language: empty (follow the source), "none" or a 3-letter code. */
export const isOutputLanguage = (s: string): boolean => s === "" || s === LANG_NONE || isLanguageCode(s);
