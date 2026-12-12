import { useAccountId } from "@platform/auth/AccountAccess";
import { Plus, Trash2, X } from "lucide-react";
import {
  SPEAKER_COLORS,
  type ImportedAudioAnnotationSpeaker,
} from "@features/audio-annotation/model";
import type { AudioAnnotationSpeaker } from "@features/audio-annotation/types";
import type { SpeakerImportSource } from "@features/audio-annotation/speakerImportSource";
import { CustomColorPicker } from "@fpl/controls";
import { SpeakerImportPanel } from "./SpeakerImportPanel";

export function AudioAnnotationSpeakerManager({
  open,
  projectId,
  projectTitle,
  speakers,
  onChange,
  onImport,
  onDelete,
  onClose,
  importSource,
}: {
  open: boolean;
  projectId: string;
  projectTitle: string;
  speakers: AudioAnnotationSpeaker[];
  onChange: (speakers: AudioAnnotationSpeaker[]) => void;
  onImport: (speakers: ImportedAudioAnnotationSpeaker[]) => number;
  onDelete: (speaker: AudioAnnotationSpeaker) => void;
  onClose: () => void;
  importSource?: SpeakerImportSource;
}) {
  const accountId = useAccountId();
  const add = () => {
    if (speakers.length >= 64) return;
    const used = new Set(
      speakers.map((speaker) => speaker.name.toLocaleLowerCase("zh-CN")),
    );
    let index = speakers.length + 1;
    while (used.has(`说话人 ${index}`.toLocaleLowerCase("zh-CN"))) index += 1;
    onChange([
      ...speakers,
      {
        id: crypto.randomUUID(),
        name: `说话人 ${index}`,
        color: SPEAKER_COLORS[speakers.length % SPEAKER_COLORS.length]!,
      },
    ]);
  };
  const rename = (speaker: AudioAnnotationSpeaker, name: string) => {
    const normalized = name.trim().toLocaleLowerCase("zh-CN");
    if (!normalized) return;
    if (
      speakers.some(
        (item) =>
          item.id !== speaker.id &&
          item.name.trim().toLocaleLowerCase("zh-CN") === normalized,
      )
    )
      return;
    onChange(
      speakers.map((item) =>
        item.id === speaker.id ? { ...item, name } : item,
      ),
    );
  };
  if (!open) return null;
  return (
    <div className="annotation-modal-backdrop" role="presentation">
      <section
        className="annotation-modal annotation-speaker-modal"
        role="dialog"
        aria-modal="true"
        aria-label="管理说话人"
      >
        <header>
          <div>
            <span className="eyebrow">任务内名单</span>
            <h2>管理说话人</h2>
          </div>
          <button
            type="button"
            className="icon-btn"
            aria-label="关闭"
            onClick={onClose}
          >
            <X aria-hidden />
          </button>
        </header>
        <SpeakerImportPanel
          key={JSON.stringify([accountId, projectId])}
          speakers={speakers}
          source={importSource}
          projectTitle={projectTitle}
          onImport={onImport}
        />
        <div className="annotation-speaker-list">
          {speakers.map((speaker, index) => (
            <div key={speaker.id}>
              <CustomColorPicker
                compact
                value={speaker.color}
                ariaLabel={`${speaker.name}颜色`}
                colors={SPEAKER_COLORS}
                onChange={(color) =>
                  onChange(
                    speakers.map((item) =>
                      item.id === speaker.id ? { ...item, color } : item,
                    ),
                  )
                }
              />
              <input
                aria-label={`说话人 ${index + 1} 名称`}
                value={speaker.name}
                maxLength={80}
                onChange={(event) => rename(speaker, event.target.value)}
              />
              <button
                type="button"
                aria-label={`删除说话人${speaker.name}`}
                onClick={() => onDelete(speaker)}
              >
                <Trash2 aria-hidden />
              </button>
            </div>
          ))}
          {!speakers.length ? (
            <p>还没有说话人。添加后即可分配给片段。</p>
          ) : null}
        </div>
        <footer>
          <button
            type="button"
            className="btn"
            disabled={speakers.length >= 64}
            onClick={add}
          >
            <Plus aria-hidden /> 添加说话人
          </button>
          <button type="button" className="btn primary" onClick={onClose}>
            完成
          </button>
        </footer>
      </section>
    </div>
  );
}
