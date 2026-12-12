import { useId, useLayoutEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { FileUp, Users } from "lucide-react";
import { CustomSelect } from "@fpl/controls";
import { LoadingState } from "@shared/ui/LoadingState";
import {
  planSpeakerImport,
  type ImportedAudioAnnotationSpeaker as Character,
} from "./model";
import type { AudioAnnotationSpeaker } from "./types";
import { audioAnnotationQueryKeys as keys } from "./queryKeys";
import type { SpeakerImportSource } from "./speakerImportSource";
import { readSpeakerImportFile } from "./speakerImportFile";

type ImportTarget = {
  speakers: AudioAnnotationSpeaker[];
  onImport: (speakers: Character[]) => number;
};

function Preview({
  characters,
  speakers,
  onImport,
  isCurrent,
}: ImportTarget & {
  characters: Character[];
  isCurrent: () => boolean;
}) {
  const { additions, invalid, duplicate, overflow } = planSpeakerImport(
    speakers,
    characters,
  );
  const confirmed = useRef(false);
  const [added, setAdded] = useState<number>();
  if (!characters.length)
    return <p role="status">这个 Galgame 工程还没有角色。</p>;
  if (added !== undefined)
    return <p role="status">已加入 {added} 个角色名。</p>;
  const skipped = [
    invalid && `空名或超过 80 字 ${invalid} 个`,
    duplicate && `重名 ${duplicate} 个`,
    overflow && `超出 64 人上限 ${overflow} 个`,
  ].filter(Boolean);
  return (
    <div className="annotation-cast-preview">
      <p role="status">
        待加入 {additions.length} 人
        {skipped.length ? `，已跳过${skipped.join("、")}` : ""}。
      </p>
      {additions.length > 0 && (
        <>
          <ul aria-label="待加入的角色">
            {additions.map((item) => (
              <li key={item.name}>
                <i
                  aria-hidden
                  style={{ backgroundColor: item.color ?? undefined }}
                />
                {item.name}
              </li>
            ))}
          </ul>
          <button
            type="button"
            className="btn primary"
            onClick={() => {
              if (confirmed.current || !isCurrent()) return;
              confirmed.current = true;
              setAdded(onImport(additions));
            }}
          >
            <Users aria-hidden />
            确认导入
          </button>
        </>
      )}
    </div>
  );
}

type ReadState =
  | { status: "loading" }
  | { status: "error"; message: string }
  | {
      status: "ready";
      generation: number;
      name: string;
      characters: Character[];
    };

function LocalRoster(props: ImportTarget) {
  const input = useRef<HTMLInputElement>(null);
  const generation = useRef(0);
  const [state, setState] = useState<ReadState>();
  useLayoutEffect(
    () => () => {
      generation.current++;
    },
    [],
  );
  async function read(file: File) {
    const current = ++generation.current;
    setState({ status: "loading" });
    try {
      const characters = await readSpeakerImportFile(file);
      if (current === generation.current)
        setState({
          status: "ready",
          generation: current,
          name: file.name,
          characters,
        });
    } catch (error) {
      if (current === generation.current)
        setState({
          status: "error",
          message:
            error instanceof Error
              ? error.message
              : "名单读取失败，请重新选择。",
        });
    }
  }
  return (
    <>
      <small>
        选择 Galgame 工坊导出的 JSON 角色名单（最多 1
        MiB）。仅在本机预览，文件不会上传。
      </small>
      <input
        type="file"
        accept=".json,application/json"
        hidden
        aria-label="Galgame 角色名单文件"
        ref={input}
        onChange={(event) => {
          const file = event.target.files?.[0];
          event.target.value = "";
          if (file) void read(file);
        }}
      />
      <button
        type="button"
        className="btn"
        onClick={() => input.current?.click()}
      >
        <FileUp aria-hidden />
        选择角色名单
      </button>
      {state?.status === "loading" && <p role="status">正在读取角色名单…</p>}
      {state?.status === "error" && <p role="alert">{state.message}</p>}
      {state?.status === "ready" && (
        <>
          <small>{state.name}</small>
          <Preview
            key={state.generation}
            {...props}
            characters={state.characters}
            isCurrent={() => generation.current === state.generation}
          />
        </>
      )}
    </>
  );
}

const importQuery = { gcTime: 0, retry: false, staleTime: 0 };
function AuthorizedProjects({
  source,
  projectTitle,
  ...props
}: ImportTarget & { source: SpeakerImportSource; projectTitle: string }) {
  const scope = useId();
  const cache = useQueryClient();
  const [selection, setSelection] = useState("");
  const catalogKey = [...keys.speakerImportProjects, scope];
  const catalog = useQuery({
    ...importQuery,
    queryKey: catalogKey,
    queryFn: ({ signal }) => source.listProjects(signal),
  });
  const projects =
    catalog.isSuccess && catalog.fetchStatus === "idle"
      ? catalog.data
      : undefined;
  const projectId = projects?.find((p) => p.id === selection)?.id ?? "";
  const storyKey = [...keys.speakerImportStory(projectId), scope];
  const story = useQuery({
    ...importQuery,
    queryKey: storyKey,
    queryFn: ({ signal }) => source.listSpeakers(projectId, signal),
    enabled: !!projectId,
  });
  const characters =
    projectId && story.isSuccess && story.fetchStatus === "idle"
      ? story.data
      : undefined;
  // Query notifications are batched. Recheck both snapshots before merging.
  function isCurrent() {
    return (
      [
        [catalogKey, projects],
        [storyKey, characters],
      ] as const
    ).every(([key, expected]) => {
      const current = cache.getQueryState(key);
      return (
        current?.status === "success" &&
        current.fetchStatus === "idle" &&
        !current.isInvalidated &&
        current.data === expected
      );
    });
  }
  if (catalog.isError)
    return (
      <p role="alert">无法读取 Galgame 工程，请检查同源服务连接和访问权限。</p>
    );
  if (!projects)
    return <LoadingState label="正在读取 Galgame 工程…" variant="region" />;
  if (!projects.length) return <p>暂无可导入的 Galgame 工程。</p>;
  const title = projectTitle.trim().toLocaleLowerCase("zh-CN");
  return (
    <>
      <small>选择工程后将读取该工程的故事文档，预览角色名和主题色。</small>
      <CustomSelect
        ariaLabel="角色来源工程"
        placeholder="请选择 Galgame 工程"
        value={projectId}
        options={projects.map(({ id, title: name }) => {
          const normalized = name.trim().toLocaleLowerCase("zh-CN");
          return {
            value: id,
            label: name,
            description:
              title &&
              normalized &&
              (title.includes(normalized) || normalized.includes(title))
                ? "与任务名称相近"
                : undefined,
          };
        })}
        onChange={setSelection}
      />
      {selection && !projectId ? (
        <p role="alert">原工程已不可用，请重新选择。</p>
      ) : null}
      {projectId && story.isFetching ? (
        <p role="status">正在读取角色…</p>
      ) : null}
      {projectId && story.isError ? (
        <p role="alert">角色读取失败，请检查访问权限或稍后重试。</p>
      ) : null}
      {characters && (
        <Preview
          key={projectId}
          {...props}
          characters={characters}
          isCurrent={isCurrent}
        />
      )}
    </>
  );
}

export function SpeakerImportPanel({
  source,
  projectTitle,
  ...props
}: ImportTarget & { source?: SpeakerImportSource; projectTitle: string }) {
  const [online, setOnline] = useState(false);
  return (
    <section className="annotation-speaker-import annotation-cast-import">
      <div>
        <strong>从 Galgame 工坊导入角色</strong>
      </div>
      {online && source ? (
        <AuthorizedProjects
          source={source}
          projectTitle={projectTitle}
          {...props}
        />
      ) : (
        <LocalRoster {...props} />
      )}
      {source && (
        <button
          type="button"
          className="annotation-cast-source"
          onClick={() => setOnline(!online)}
        >
          {online ? "返回本地名单" : "浏览已授权工程"}
        </button>
      )}
    </section>
  );
}
