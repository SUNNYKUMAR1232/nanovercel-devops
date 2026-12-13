const ENV_KEY = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** Parse a dotenv file without expanding variables or importing comments. */
export function parseEnvText(text: string): Record<string, string> {
  const values: Record<string, string> = {};
  for (const [lineNumber, rawLine] of text.split(/\r?\n/).entries()) {
    let line = rawLine.trim();
    if (!line || line.startsWith('#')) continue;
    if (line.startsWith('export ')) line = line.slice(7).trimStart();
    const separator = line.indexOf('=');
    if (separator <= 0) throw new Error(`Line ${lineNumber + 1}: expected KEY=value`);
    const key = line.slice(0, separator).trim();
    if (!ENV_KEY.test(key)) throw new Error(`Line ${lineNumber + 1}: invalid variable name "${key}"`);
    if (Object.prototype.hasOwnProperty.call(values, key)) throw new Error(`Duplicate variable "${key}"`);
    let value = line.slice(separator + 1).trim();
    if ((value.startsWith('"') && value.endsWith('"')) || (value.startsWith("'") && value.endsWith("'"))) {
      value = value.slice(1, -1);
    }
    values[key] = value;
  }
  return values;
}
