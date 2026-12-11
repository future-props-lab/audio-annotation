import { AnnotationEditorState } from "./model/editorState";
import { useEditorSave } from "@fpl/core-ui/lifecycle";
import { annotationSnapshot as snapshot } from "./model/snapshot";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  getAudioAnnotationDocument,
  getAudioAnnotationProject,
  getAudioAnnotationWaveform,
  putAudioAnnotationDocument,
  putAudioAnnotationWaveform,
} from "@features/audio-annotation/api";
import {
  duplicateSegmentForOverlap,
  languageLabel,
  loadPreferredDisplayLanguage,
  mergeWithNext,
  sameSegmentSpeakers,
  segmentSpeakerIds,
  segmentSpeakerEmotions,
  segmentLanguageCodes,
  segmentSearchableText,
  PRIMARY_DISPLAY_LANGUAGE,
  storePreferredDisplayLanguage,
  splitSegment,
  WAVEFORM_ZOOM_RATIOS,
} from "@features/audio-annotation/model";
import type {
  AnnotationSnapshot,
  AudioAnnotationSegment,
  AudioAnnotationSpeaker,
} from "@features/audio-annotation/types";
import type { AnnotationPlayback as AudioWaveformHandle } from "./playback";
import { publishResourceRevision } from "@platform/sync/resourceBroadcast";
import { ApiError } from "@platform/api/client";
import { useSegmentTranscription } from "@features/audio-annotation/segmentTranscription";
import { audioAnnotationQueryKeys } from "@features/audio-annotation/queryKeys";

export function useAudioAnnotationEditorController({
  projectId,
  accountId,
  onBack,
  registerNavigationGuard,
}: {
  projectId: string;
  accountId: string;
  onBack: () => void;
  registerNavigationGuard: (
    guard: ((continueNavigation: () => void) => boolean) | null,
  ) => void;
}) {
  const queryClient = useQueryClient();
  const waveformRef = useRef<AudioWaveformHandle>(null);
  const editor = useMemo(
    () => new AnnotationEditorState({ accountId, projectId }),
    [accountId, projectId],
  );
  const currentEditor = useRef<AnnotationEditorState | null>(editor);
  currentEditor.current = editor;
  useEffect(() => {
    currentEditor.current = editor;
    return () => {
      if (currentEditor.current === editor) currentEditor.current = null;
    };
  }, [editor]);
  const editState = useSyncExternalStore(editor.subscribe, editor.getSnapshot);
  const { document, dirty, undo: undoStack, redo: redoStack } = editState;
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [currentMs, setCurrentMs] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [previewingSegmentId, setPreviewingSegmentId] = useState<string | null>(
    null,
  );
  const [rate, setRate] = useState("1");
  const [volume, setVolume] = useState(0.8);
  const [zoomRatio, setZoomRatio] = useState(1);
  const [waveformViewport, setWaveformViewport] = useState({
    startMs: 0,
    endMs: 0,
  });
  const [focusSelectionMode, setFocusSelectionMode] = useState(false);
  const [search, setSearch] = useState("");
  const [languageFilter, setLanguageFilter] = useState("all");
  const storedDisplayLanguage = useRef(
    loadPreferredDisplayLanguage(projectId, window.localStorage),
  );
  const [preferredDisplayLanguage, setPreferredDisplayLanguage] = useState(
    storedDisplayLanguage.current ?? PRIMARY_DISPLAY_LANGUAGE,
  );
  const [statusFilter, setStatusFilter] = useState("all");
  const dirtyRef = useRef(dirty);
  const [conflict, setConflict] = useState(false);
  const conflictRef = useRef(conflict);
  conflictRef.current = conflict;
  const saveFlight = useRef<Promise<unknown> | null>(null);
  const [notice, setNotice] = useState("");
  const [speakerManager, setSpeakerManager] = useState(false);
  const [emotionManager, setEmotionManager] = useState(false);
  const [deleteSpeaker, setDeleteSpeaker] =
    useState<AudioAnnotationSpeaker | null>(null);
  const [deleteSpeakerReplacement, setDeleteSpeakerReplacement] =
    useState("unassigned");
  const [confirmMerge, setConfirmMerge] = useState(false);
  const [confirmLeave, setConfirmLeave] = useState(false);
  const [pendingNavigation, setPendingNavigation] = useState<
    (() => void) | null
  >(null);
  const [exportOpen, setExportOpen] = useState(false);
  const [textImportOpen, setTextImportOpen] = useState(false);
  const [textImportValue, setTextImportValue] = useState("");
  const [textImportError, setTextImportError] = useState("");
  dirtyRef.current = dirty;

  const projectQuery = useQuery({
    queryKey: audioAnnotationQueryKeys.project(projectId),
    queryFn: () => getAudioAnnotationProject(projectId),
  });
  const documentQuery = useQuery({
    queryKey: audioAnnotationQueryKeys.document(projectId),
    queryFn: () => getAudioAnnotationDocument(projectId),
  });
  const waveformQuery = useQuery({
    queryKey: audioAnnotationQueryKeys.waveform(projectId),
    queryFn: () => getAudioAnnotationWaveform(projectId),
  });
  const project = projectQuery.data;
  const waveform = waveformQuery.data;

  useEffect(() => {
    if (!document && documentQuery.data) {
      editor.load(documentQuery.data);
      setSelectedId(documentQuery.data.segments[0]?.id ?? null);
      if (!storedDisplayLanguage.current) {
        const initialLanguage = documentQuery.data.segments.some((segment) =>
          segmentLanguageCodes(segment).includes("zh"),
        )
          ? "zh"
          : PRIMARY_DISPLAY_LANGUAGE;
        storedDisplayLanguage.current = initialLanguage;
        setPreferredDisplayLanguage(initialLanguage);
        storePreferredDisplayLanguage(
          projectId,
          initialLanguage,
          window.localStorage,
        );
      }
    }
  }, [document, documentQuery.data, projectId, editor]);

  const [failedSaveVersion, setFailedSaveVersion] = useState<{scope: AnnotationEditorState; version: number} | null>(null);
  const save = useMutation({
    mutationFn: async (input: {
      scope: AnnotationEditorState;
      project: string;
      data: AnnotationSnapshot;
      revision: number;
      version: number;
    }) => ({
      saved: await putAudioAnnotationDocument(
        input.project,
        input.revision,
        input.data,
      ),
      version: input.version,
      scope: input.scope,
    }),
    onSuccess: ({ saved, version: savedVersion, scope }) => {
      if (scope !== currentEditor.current) return;
      queryClient.setQueryData(
        audioAnnotationQueryKeys.document(projectId),
        saved,
      );
      editor.saved(saved, savedVersion);
      setFailedSaveVersion(null);
      setNotice("");
      publishResourceRevision({
        kind: "audio-annotation",
        id: projectId,
        revision: saved.revision,
      });
      void queryClient.invalidateQueries({
        queryKey: audioAnnotationQueryKeys.project(projectId),
      });
    },
    onError: (error, input) => {
      if (input.scope !== currentEditor.current) return;
      setFailedSaveVersion({scope: input.scope, version: input.version});
      if (
        error instanceof ApiError &&
        error.problem.code === "revision_conflict"
      ) {
        conflictRef.current = true;
        setConflict(true);
      } else
        setNotice(error instanceof Error ? error.message : "保存失败，请重试");
    },
  });

  const { mutateAsync: submitSave } = save;
  // Autosave, manual save and close share one drain. A receipt for an older
  // version advances CAS, then the loop persists any edits made in flight.
  const drainSave = useCallback(async (signal?: AbortSignal) => {
    for (;;) {
      signal?.throwIfAborted();
      if (currentEditor.current !== editor) throw new Error("标注编辑会话已经切换。");
      if (saveFlight.current) { await saveFlight.current; continue; }
      const current = editor.getSnapshot();
      if (!current.document) throw new Error("标注文档仍在加载，请稍后重试。");
      if (conflictRef.current) throw new Error("标注存在保存冲突，请先处理冲突。");
      if (!current.dirty) return;
      const flight = submitSave({scope: editor, project: projectId,
        data: snapshot(current.document), revision: current.document.revision,
        version: current.version});
      saveFlight.current = flight;
      try { await flight; }
      finally { if (saveFlight.current === flight) saveFlight.current = null; }
    }
  }, [editor, projectId, submitSave]);
  const flushSave = useCallback(() => { void drainSave().catch(() => {}); }, [drainSave]);
  useEditorSave((signal) => drainSave(signal));

  useEffect(() => {
    if (!dirty || conflict || save.isPending || (failedSaveVersion?.scope === editor && failedSaveVersion.version === editState.version)) return;
    const timer = window.setTimeout(flushSave, 800);
    return () => window.clearTimeout(timer);
  }, [conflict, dirty, document, flushSave, save.isPending, failedSaveVersion, editState.version]);

  useEffect(() => {
    const beforeUnload = (event: BeforeUnloadEvent) => {
      if (!editor.getSnapshot().dirty && !saveFlight.current) return;
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", beforeUnload);
    return () => window.removeEventListener("beforeunload", beforeUnload);
  }, [dirty]);

  useEffect(() => {
    registerNavigationGuard((continueNavigation) => {
      if (!dirtyRef.current) return false;
      setPendingNavigation(() => continueNavigation);
      return true;
    });
    return () => registerNavigationGuard(null);
  }, [registerNavigationGuard]);

  const applySnapshot = (next: AnnotationSnapshot, record = true) => {
    editor.replace(next, record);
    setNotice("");
  };

  const mutateSegments = (segments: AudioAnnotationSegment[] | null) => {
    if (document && segments)
      applySnapshot({ ...snapshot(document), segments });
  };

  const selected =
    document?.segments.find((segment) => segment.id === selectedId) ?? null;
  const selectedIndex =
    document?.segments.findIndex((segment) => segment.id === selectedId) ?? -1;
  const nextSegment =
    selectedIndex >= 0 ? document?.segments[selectedIndex + 1] : undefined;
  const previousSegment =
    selectedIndex > 0 ? document?.segments[selectedIndex - 1] : undefined;
  const snappedToPrevious =
    Boolean(previousSegment && selected) &&
    previousSegment!.end_ms === selected!.start_ms;
  const snappedToNext =
    Boolean(nextSegment && selected) &&
    nextSegment!.start_ms === selected!.end_ms;
  const overlapsPrevious =
    Boolean(previousSegment && selected) &&
    previousSegment!.end_ms > selected!.start_ms;
  const overlapsNext =
    Boolean(nextSegment && selected) &&
    nextSegment!.start_ms < selected!.end_ms;
  const canSnapToPrevious =
    Boolean(previousSegment && selected) &&
    !snappedToPrevious &&
    !overlapsPrevious;
  const canSnapToNext =
    Boolean(nextSegment && selected) && !snappedToNext && !overlapsNext;
  const speakerById = useMemo(
    () =>
      new Map(document?.speakers.map((speaker) => [speaker.id, speaker]) ?? []),
    [document?.speakers],
  );
  const visibleSegments = useMemo(() => {
    if (!document) return [];
    const needle = search.trim().toLocaleLowerCase("zh-CN");
    return document.segments.filter((segment) => {
      if (statusFilter !== "all" && segment.status !== statusFilter)
        return false;
      const languages = segmentLanguageCodes(segment);
      if (
        languageFilter !== "all" &&
        (languageFilter === "unlabeled"
          ? languages.length > 0
          : !languages.includes(languageFilter))
      )
        return false;
      const speaker =
        segmentSpeakerIds(segment)
          .map((speakerId) => speakerById.get(speakerId)?.name)
          .filter(Boolean)
          .join(" ") || "未指定";
      return (
        !needle ||
        `${speaker} ${segmentSpeakerEmotions(segment)
          .map((item) => item.emotion)
          .join(" ")} ${segmentSearchableText(segment)} ${languages
          .map(languageLabel)
          .join(" ")}`
          .toLocaleLowerCase("zh-CN")
          .includes(needle)
      );
    });
  }, [document, languageFilter, search, speakerById, statusFilter]);

  const undo = () => editor.undo();
  const redo = () => editor.redo();

  const doSplit = () => {
    if (!document || !selected) return;
    const next = splitSegment(document.segments, selected.id, currentMs);
    if (!next) {
      setNotice("播放位置需要距离片段边界至少 100 毫秒");
      return;
    }
    mutateSegments(next);
  };
  const addOverlappingSegment = () => {
    if (!document || !selected) return;
    const id = crypto.randomUUID();
    mutateSegments(
      duplicateSegmentForOverlap(document.segments, selected.id, () => id),
    );
    setSelectedId(id);
  };
  const doMerge = () => {
    if (!document || !selected || !nextSegment) return;
    if (
      segmentSpeakerIds(selected).length &&
      segmentSpeakerIds(nextSegment).length &&
      !sameSegmentSpeakers(selected, nextSegment)
    ) {
      setConfirmMerge(true);
      return;
    }
    mutateSegments(mergeWithNext(document.segments, selected.id));
  };

  const toggleSelectedPreview = () => {
    if (!selected) return;
    if (playing && previewingSegmentId === selected.id) {
      waveformRef.current?.pause();
      setPreviewingSegmentId(null);
      return;
    }
    setPreviewingSegmentId(selected.id);
    waveformRef.current?.playRange(selected.start_ms, selected.end_ms);
  };

  useEffect(() => {
    const keyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      if (target?.matches("input, textarea, [contenteditable=true]")) return;
      if (event.key === " ") {
        event.preventDefault();
        waveformRef.current?.playPause();
      } else if (event.key.toLocaleLowerCase() === "s") {
        event.preventDefault();
        doSplit();
      } else if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLocaleLowerCase() === "z"
      ) {
        event.preventDefault();
        if (event.shiftKey) redo();
        else undo();
      } else if (event.key === "Escape") {
        setFocusSelectionMode(false);
      }
    };
    window.addEventListener("keydown", keyDown);
    return () => window.removeEventListener("keydown", keyDown);
  });

  const updateSelected = (
    changes: Partial<AudioAnnotationSegment>,
    record = true,
  ) => {
    if (!document || !selected) return;
    const segments = document.segments.map((segment) =>
      segment.id === selected.id ? { ...segment, ...changes } : segment,
    );
    applySnapshot({ ...snapshot(document), segments }, record);
  };

  const segmentTranscription = useSegmentTranscription({
    projectId,
    accountId,
    readDocument: () => editor.getSnapshot().document,
    applySnapshot: (next: AnnotationSnapshot) => editor.replace(next),
    selected,
    conflict,
    waveformRef,
    setNotice,
  });

  const savePeaks = useMutation({
    mutationFn: (peaks: number[][]) =>
      putAudioAnnotationWaveform(projectId, waveform!, peaks),
    onSuccess: () => void waveformQuery.refetch(),
    onError: () => setNotice("波形缓存保存失败，下次打开时会重新生成。"),
  });

  const reloadServer = async () => {
    const result = await documentQuery.refetch();
    if (!result.data) return;
    editor.load(result.data);
    setSelectedId(result.data.segments[0]?.id ?? null);
    setConflict(false);
  };

  if (projectQuery.isError || documentQuery.isError || waveformQuery.isError) {
    return { status: "error" as const, onBack };
  }
  if (
    projectQuery.isLoading ||
    documentQuery.isLoading ||
    waveformQuery.isLoading ||
    !project ||
    !document ||
    !waveform
  ) {
    return { status: "loading" as const };
  }

  const saveLabel = conflict
    ? "检测到版本冲突"
    : save.isPending
      ? "保存中…"
      : dirty
        ? "等待保存"
        : "已自动保存";
  const viewportDurationMs = project.duration_ms / zoomRatio;
  const maxViewportStartMs = Math.max(
    0,
    project.duration_ms - viewportDurationMs,
  );
  const zoomCenterMs =
    waveformViewport.endMs > waveformViewport.startMs
      ? (waveformViewport.startMs + waveformViewport.endMs) / 2
      : currentMs;
  const applyZoom = (nextRatio: number, anchorMs = zoomCenterMs) => {
    const next = Math.min(
      WAVEFORM_ZOOM_RATIOS.at(-1)!,
      Math.max(WAVEFORM_ZOOM_RATIOS[0], nextRatio),
    );
    setZoomRatio(next);
    waveformRef.current?.zoom(next, anchorMs);
  };

  return {
    status: "ready" as const,
    addOverlappingSegment,
    applySnapshot,
    applyZoom,
    canSnapToNext,
    canSnapToPrevious,
    confirmLeave,
    confirmMerge,
    conflict,
    currentMs,
    deleteSpeaker,
    deleteSpeakerReplacement,
    dirty,
    doMerge,
    doSplit,
    document,
    emotionManager,
    exportOpen,
    flushSave,
    focusSelectionMode,
    languageFilter,
    maxViewportStartMs,
    mutateSegments,
    nextSegment,
    notice,
    onBack,
    overlapsNext,
    overlapsPrevious,
    pendingNavigation,
    playing,
    preferredDisplayLanguage,
    previewingSegmentId,
    previousSegment,
    project,
    projectId,
    rate,
    redo,
    redoStack,
    registerNavigationGuard,
    reloadServer,
    save,
    saveLabel,
    savePeaks,
    search,
    segmentTranscription,
    selected,
    selectedId,
    selectedIndex,
    setConfirmLeave,
    setConfirmMerge,
    setCurrentMs,
    setDeleteSpeaker,
    setDeleteSpeakerReplacement,
    setEmotionManager,
    setExportOpen,
    setFocusSelectionMode,
    setLanguageFilter,
    setNotice,
    setPendingNavigation,
    setPlaying,
    setPreferredDisplayLanguage,
    setPreviewingSegmentId,
    setRate,
    setSearch,
    setSelectedId,
    setSpeakerManager,
    setStatusFilter,
    setTextImportError,
    setTextImportOpen,
    setTextImportValue,
    setVolume,
    setWaveformViewport,
    setZoomRatio,
    snappedToNext,
    snappedToPrevious,
    speakerById,
    speakerManager,
    statusFilter,
    beginTextEdit: () => editor.beginTextEdit(),
    endTextEdit: () => editor.endTextEdit(),
    discardChanges: () => editor.discard(),
    textImportError,
    textImportOpen,
    textImportValue,
    toggleSelectedPreview,
    undo,
    undoStack,
    updateSelected,
    visibleSegments,
    volume,
    waveform,
    waveformRef,
    waveformViewport,
    zoomRatio,
  };
}

export type AudioAnnotationEditorController = Extract<
  ReturnType<typeof useAudioAnnotationEditorController>,
  { status: "ready" }
>;
