import type { ImportedAudioAnnotationSpeaker } from "./model";

const maxBytes = 1024 * 1024;
const invalid = "请选择 Galgame 工坊导出的 UTF-8 JSON 角色名单。";

function record(
  value: unknown,
  keys: string[],
): value is Record<string, unknown> {
  return (
    !!value &&
    typeof value === "object" &&
    !Array.isArray(value) &&
    Object.keys(value).length === keys.length &&
    keys.every((key) => Object.hasOwn(value, key))
  );
}

export async function readSpeakerImportFile(
  file: File,
): Promise<ImportedAudioAnnotationSpeaker[]> {
  if (file.size > maxBytes)
    throw new Error("名单超过 1 MiB，请在 Galgame 工坊筛选角色后重新导出。");
  if (!file.size || !file.name.toLowerCase().endsWith(".json"))
    throw new Error(invalid);
  let data: unknown;
  try {
    const bytes = await file.arrayBuffer();
    if (bytes.byteLength !== file.size) throw new Error(invalid);
    data = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(bytes));
  } catch {
    throw new Error(invalid);
  }
  if (
    !record(data, ["format", "version", "characters"]) ||
    data.format !== "fpl.galgame-speakers" ||
    !Array.isArray(data.characters)
  )
    throw new Error(invalid);
  if (data.version !== 1)
    throw new Error("不支持此角色名单版本，请重新导出版本 1 的名单。");
  if (!data.characters.length) throw new Error("名单中没有角色。");
  if (data.characters.length > 200)
    throw new Error("一份名单最多包含 200 个角色。");
  return data.characters.map((entry, index) => {
    if (
      !record(entry, ["name", "color"]) ||
      typeof entry.name !== "string" ||
      !entry.name.trim() ||
      Array.from(entry.name.trim()).length > 120 ||
      /\p{Cs}/u.test(entry.name) ||
      typeof entry.color !== "string" ||
      !/^#[0-9a-f]{6}$/i.test(entry.color)
    ) {
      throw new Error(
        `名单中第 ${index + 1} 个角色的名称或颜色无效，请重新导出。`,
      );
    }
    // No source IDs cross the file boundary. The editor assigns IDs on confirmation.
    return { id: "", name: entry.name.trim(), color: entry.color };
  });
}
