import type { ReactNode } from "react";
import { QueryFeedback } from "@shared/ui/QueryFeedback";
import {
  WorkshopAppChrome,
  WorkshopSearch,
} from "@shared/ui/WorkshopAppChrome";
import { useMemo, useRef, useState, type ChangeEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { FileJson, Maximize2, Pencil, Plus, Trash2, X } from "lucide-react";
import {
  deleteAudioAnnotationProject,
  listAudioAnnotationProjects,
  renameAudioAnnotationProject,
} from "@features/audio-annotation/api";
import {
  formatDuration,
  parseAudioAnnotationImportFile,
} from "@features/audio-annotation/model";
import type {
  AudioAnnotationImportFile,
  AudioAnnotationProject,
} from "@features/audio-annotation/types";
import { audioAnnotationQueryKeys } from "@features/audio-annotation/queryKeys";
import { ConfirmDialog } from "@fpl/controls";
import { AudioAnnotationProjectDialog } from "./AudioAnnotationProjectDialog";
import { ProjectLibraryCard } from "@shared/ui/project-library/cards";
import "@features/audio-annotation/audio-annotation.css";
import "./audio-annotation-compact.css";

function readTextFile(file: Blob) {
  if (typeof file.text === "function") return file.text();
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result ?? ""));
    reader.onerror = () => reject(reader.error ?? new Error("文件读取失败"));
    reader.readAsText(file);
  });
}

export function AudioAnnotationProjectsPage({
  utilities,
  onOpen,
}: {
  utilities?: ReactNode;
  onOpen: (projectId: string) => void;
}) {
  const client = useQueryClient();
  const importInput = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [dialog, setDialog] = useState<{
    id: number;
    imported: AudioAnnotationImportFile | null;
  } | null>(null);
  const importSequence = useRef(0);
  const newProject = () => {
    importSequence.current++;
    setNotice("");
    setDialog({ id: importSequence.current, imported: null });
  };
  const [renaming, setRenaming] = useState<AudioAnnotationProject | null>(null);
  const [renameValue, setRenameValue] = useState("");
  const [deleting, setDeleting] = useState<AudioAnnotationProject | null>(null);
  const [notice, setNotice] = useState("");
  const projectsQuery = useQuery({
    queryKey: audioAnnotationQueryKeys.projectList(query),
    queryFn: () => listAudioAnnotationProjects(query),
    refetchOnMount: "always",
    refetchOnWindowFocus: true,
  });
  const projects = useMemo(
    () => projectsQuery.data?.items ?? [],
    [projectsQuery.data?.items],
  );
  const summary = useMemo(
    () => ({
      projects: projects.length,
      segments: projects.reduce((sum, item) => sum + item.segment_count, 0),
    }),
    [projects],
  );

  const invalidate = () =>
    client.invalidateQueries({ queryKey: audioAnnotationQueryKeys.projects });
  const rename = useMutation({
    mutationFn: () => renameAudioAnnotationProject(renaming!, renameValue),
    onSuccess: () => {
      setRenaming(null);
      void invalidate();
    },
  });
  const remove = useMutation({
    mutationFn: () => deleteAudioAnnotationProject(deleting!),
    onSuccess: () => {
      setDeleting(null);
      void invalidate();
    },
  });

  const readImport = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    const sequence = ++importSequence.current;
    try {
      const parsed = parseAudioAnnotationImportFile(
        JSON.parse(await readTextFile(file)),
      );
      if (sequence !== importSequence.current) return;
      setDialog({ id: sequence, imported: parsed });
      setNotice("");
    } catch (caught) {
      if (sequence !== importSequence.current) return;
      setNotice(caught instanceof Error ? caught.message : "项目 JSON 无效");
    }
  };

  return (
    <section className="page workshop-page workshop-projects-page annotation-projects-page">
      <WorkshopAppChrome
        utilities={utilities}
        showThemeToggle={false}
        title="我的标注任务"
        actions={
          <>
            <WorkshopSearch
              label="搜索标注任务"
              placeholder="搜索任务名称…"
              value={query}
              onChange={setQuery}
            />
            <div className="annotation-project-stats" aria-label="任务统计">
              <span>
                <strong>{summary.projects}</strong> 个任务
              </span>
              <span>
                <strong>{summary.segments}</strong> 个片段
              </span>
            </div>

            <div className="annotation-project-actions">
              <input
                ref={importInput}
                hidden
                type="file"
                accept="application/json,.json"
                aria-label="导入项目 JSON"
                onChange={(event) => void readImport(event)}
              />
              <button
                type="button"
                className="workshop-secondary"
                onClick={() => importInput.current?.click()}
              >
                <FileJson aria-hidden /> 导入项目
              </button>
              <button
                type="button"
                className="workshop-primary"
                onClick={newProject}
              >
                <Plus aria-hidden /> 新建任务
              </button>
            </div>
          </>
        }
      />
      {notice ? (
        <p className="annotation-error" role="alert">
          {notice}
        </p>
      ) : null}

      <QueryFeedback
        error={projectsQuery.error}
        pending={projectsQuery.isLoading}
        onRetry={projectsQuery.refetch}
      />
      {projects.length ? (
        <div className="workshop-project-grid">
          {projects.map((project) => {
            const progress = project.segment_count
              ? Math.round(
                  (project.reviewed_segment_count / project.segment_count) *
                    100,
                )
              : 0;
            return (
              <ProjectLibraryCard
                key={project.id}
                project={{
                  id: project.id,
                  title: project.title,
                  updated_at: project.updated_at,
                  preview: project.preview,
                }}
                cover="audio"
                coverTitle={formatDuration(project.duration_ms)}
                coverDescription={`${project.segment_count} 个片段`}
                description={project.original_filename}
                metadata={
                  <span
                    className={`workshop-status ${
                      progress === 100 ? "completed" : "draft"
                    }`}
                  >
                    {progress}% 已校对
                  </span>
                }
                onOpen={() => onOpen(project.id)}
              >
                <div className="workshop-project-primary-actions">
                  <button type="button" onClick={() => onOpen(project.id)}>
                    <Maximize2 aria-hidden />
                    打开
                  </button>
                </div>
                <div className="workshop-project-secondary-actions">
                  <button
                    type="button"
                    aria-label={`重命名${project.title}`}
                    title="重命名"
                    onClick={() => {
                      setRenaming(project);
                      setRenameValue(project.title);
                    }}
                  >
                    <Pencil aria-hidden />
                  </button>
                  <button
                    type="button"
                    className="danger"
                    aria-label={`删除${project.title}`}
                    title="删除"
                    onClick={() => setDeleting(project)}
                  >
                    <Trash2 aria-hidden />
                  </button>
                </div>
              </ProjectLibraryCard>
            );
          })}
        </div>
      ) : !projectsQuery.isLoading ? (
        <div className="workshop-state workshop-empty">
          <span className="workshop-empty-icon">
            <Plus aria-hidden />
          </span>
          <strong>还没有录音标注任务</strong>
          <p>上传录音或从文件库选择一段音频开始。</p>
          <button
            className="workshop-primary"
            type="button"
            onClick={newProject}
          >
            <Plus aria-hidden />
            新建第一个任务
          </button>
        </div>
      ) : null}

      <AudioAnnotationProjectDialog
        key={dialog?.id}
        open={!!dialog}
        imported={dialog?.imported ?? null}
        onClose={() => setDialog(null)}
        onCreated={(project) => {
          setDialog(null);
          void invalidate();
          onOpen(project.id);
        }}
      />
      {renaming ? (
        <div className="annotation-modal-backdrop" role="presentation">
          <section
            className="annotation-modal annotation-rename-modal"
            role="dialog"
            aria-modal="true"
            aria-label="重命名标注任务"
          >
            <header>
              <h2>重命名任务</h2>
              <button
                type="button"
                className="icon-btn"
                aria-label="关闭"
                onClick={() => setRenaming(null)}
              >
                <X aria-hidden />
              </button>
            </header>
            <label className="annotation-field">
              <span>任务名称</span>
              <input
                autoFocus
                value={renameValue}
                maxLength={120}
                onChange={(event) => setRenameValue(event.target.value)}
              />
            </label>
            {rename.isError ? (
              <p className="annotation-error" role="alert">
                重命名失败，请重试。
              </p>
            ) : null}
            <footer>
              <button
                type="button"
                className="btn"
                onClick={() => setRenaming(null)}
              >
                取消
              </button>
              <button
                type="button"
                className="btn primary"
                disabled={!renameValue.trim() || rename.isPending}
                onClick={() => rename.mutate()}
              >
                保存
              </button>
            </footer>
          </section>
        </div>
      ) : null}
      <ConfirmDialog
        open={Boolean(deleting)}
        title="删除标注任务？"
        description="标注、说话人和波形数据将被删除，原始录音会继续保留在文件库中。"
        confirmLabel="删除任务"
        pending={remove.isPending}
        onCancel={() => setDeleting(null)}
        onConfirm={async () => {
          await remove.mutateAsync();
        }}
      />
    </section>
  );
}
