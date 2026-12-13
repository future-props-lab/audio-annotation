import { useRef } from "react";
import { FileAudio, TriangleAlert, Upload, X } from "lucide-react";
import { LibraryBrowser } from "@shared/ui/LibraryAttachmentPicker";
import { TransferFeedback } from "@shared/ui/TransferFeedback";
import {
  useAccountId,
  useAccountPermission,
} from "@platform/auth/AccountAccess";
import { MIN_SEGMENT_MS } from "./model/limits";
import { useAudioProjectForm } from "./useAudioProjectForm";
import type {
  AudioAnnotationImportFile,
  AudioAnnotationProject,
} from "./types";
import "./audio-annotation.css";
import "./audio-annotation-compact.css";

type Props = {
  imported: AudioAnnotationImportFile | null;
  onClose: () => void;
  onCreated: (project: AudioAnnotationProject) => void;
};

export function AudioAnnotationProjectDialog({
  open,
  ...props
}: Props & { open: boolean }) {
  const owner = useAccountId();
  const writable = useAccountPermission("content.write");
  if (!open || !owner || !writable) return null;
  return <ProjectForm key={owner} {...props} />;
}

function ProjectForm({ imported, onCreated, onClose }: Props) {
  const fileInput = useRef<HTMLInputElement>(null);
  const {
    title,
    setTitle,
    selected,
    busy,
    progress,
    libraryVersion,
    choose,
    upload,
    retryUpload,
    submit,
    error,
  } = useAudioProjectForm(imported, onCreated);
  const shortImportSegmentCount =
    imported?.kind === "future-props-transcription"
      ? imported.recognition.segments.filter(
          (segment) => segment.end_ms - segment.start_ms < MIN_SEGMENT_MS,
        ).length
      : 0;

  return (
    <div className="annotation-modal-backdrop" role="presentation">
      <TransferFeedback progress={progress} />

      <section
        className="annotation-modal"
        role="dialog"
        aria-modal="true"
        aria-label={imported ? "导入标注项目" : "新建标注任务"}
      >
        <header>
          <div>
            <span className="eyebrow">
              {imported?.kind === "future-props-transcription"
                ? "导入识别 JSON"
                : imported
                  ? "导入项目 JSON"
                  : "账号任务"}
            </span>
            <h2>{imported ? "选择对应录音" : "新建录音标注"}</h2>
          </div>
          <button
            type="button"
            className="icon-btn"
            aria-label="关闭"
            onClick={onClose}
            disabled={busy === "creating"}
          >
            <X aria-hidden />
          </button>
        </header>
        <label className="annotation-field">
          <span>任务名称</span>
          <input
            value={title}
            disabled={busy === "creating"}
            maxLength={120}
            placeholder="例如：产品访谈 08-18"
            onChange={(event) => setTitle(event.target.value)}
          />
        </label>
        {imported?.kind === "future-props-transcription" ? (
          <p className="annotation-import-note" role="note">
            导入时会自动忽略
            {shortImportSegmentCount ? ` ${shortImportSegmentCount} 个` : ""}
            短于 {MIN_SEGMENT_MS}{" "}
            毫秒的识别片段，其余片段的时间和说话人会原样保留。
          </p>
        ) : null}
        <div className="annotation-source-actions">
          <input
            ref={fileInput}
            hidden
            type="file"
            accept=".mp3,.wav,.m4a,.ogg,audio/*"
            aria-label="上传录音文件"
            disabled={!!busy}
            onChange={(event) => {
              const file = event.target.files?.[0];
              event.target.value = "";
              if (file) void upload(file);
            }}
          />
          <button
            type="button"
            className="btn"
            disabled={!!busy}
            onClick={() => fileInput.current?.click()}
          >
            <Upload aria-hidden /> 上传新录音
          </button>
          {retryUpload && (
            <button
              type="button"
              className="btn"
              disabled={!!busy}
              onClick={retryUpload}
            >
              重试上传
            </button>
          )}
        </div>
        <LibraryBrowser
          key={libraryVersion}
          picker
          accept="audio/*"
          disabled={!!busy}
          onSelect={choose}
        />
        {(selected || error) && (
          <div className="annotation-source-feedback">
            {selected && (
              <p role="status">
                <FileAudio aria-hidden />
                <span>已选录音 {selected.name}</span>
              </p>
            )}
            {error && (
              <p role="alert" data-tone={error.tone}>
                <TriangleAlert aria-hidden />
                <span>{error.message}</span>
              </p>
            )}
          </div>
        )}
        <footer>
          <button
            type="button"
            className="btn"
            onClick={onClose}
            disabled={busy === "creating"}
          >
            取消
          </button>
          <button
            type="button"
            className="btn primary"
            disabled={!selected || !!busy}
            onClick={submit}
          >
            {busy === "creating"
              ? "正在创建…"
              : imported
                ? "导入并打开"
                : "创建并打开"}
          </button>
        </footer>
      </section>
    </div>
  );
}
