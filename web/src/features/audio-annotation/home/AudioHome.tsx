import { lazy, Suspense, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { WorkshopHomeFrame, type CoreHomeProps } from "@fpl/core-ui";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { ArrowRight, FolderOpen, Plus, AudioLines } from "lucide-react";
import { listAudioAnnotationProjects } from "../api";
import { audioAnnotationQueryKeys } from "../queryKeys";
import { relativeTime } from "@shared/lib/date";
import { ProjectCoverPreview } from "@shared/ui/project-library/ProjectCoverPreview";
import hero from "./assets/hero.png";
import { formatDuration } from "../model";
const ProjectDialog = lazy(() =>
  import("../AudioAnnotationProjectsPage").then((m) => ({
    default: m.AudioAnnotationProjectDialog,
  })),
);

function HomeContent({ mascot, account }: CoreHomeProps) {
  const writable = account.permissions.includes("content.write");
  const client = useQueryClient();
  const [error, setError] = useState("");
  const [dialog, setDialog] = useState(false);
  const projects = useQuery({
    queryKey: audioAnnotationQueryKeys.projectList(""),
    queryFn: () => listAudioAnnotationProjects(),
    refetchOnMount: "always",
  });

  const recent = [...(projects.data?.items ?? [])]
    .sort(
      (a, b) =>
        b.updated_at.localeCompare(a.updated_at) || a.id.localeCompare(b.id),
    )
    .slice(0, 3);
  return (
    <>
      <WorkshopHomeFrame
        title="录音标注工坊"
        icon={<AudioLines aria-hidden />}
        className="workshop-home-frame--audio"
        links={
          <a href="/apps/audio-annotation">
            <FolderOpen aria-hidden />
            项目列表
          </a>
        }
        headline={
          <>
            让每一段声音，
            <br />
            都有清晰的注解。
          </>
        }
        description="从导入录音，到逐句听清。"
        primaryAction={
          writable ? (
            <button
              className="workshop-home-frame__primary"
              onClick={() => {
                setError("");
                setDialog(true);
              }}
            >
              <Plus aria-hidden />
              新建项目
            </button>
          ) : (
            <a
              className="workshop-home-frame__primary"
              href="/apps/audio-annotation"
            >
              <FolderOpen aria-hidden />
              浏览项目
            </a>
          )
        }
        secondaryAction={<span>导入录音，开始标注。</span>}
        illustration={{ src: hero, alt: "录音标注工坊的创作场景插画" }}
        mascot={mascot}
      >
        {error && !dialog && (
          <p className="workshop-home-frame__notice" role="alert">
            {error}
          </p>
        )}
        <section
          className="workshop-home-frame__recent"
          aria-labelledby="home-recent-heading"
        >
          <div className="workshop-home-frame__section-heading">
            <h2 id="home-recent-heading">最近项目</h2>
            <a href="/apps/audio-annotation">
              全部项目
              <ArrowRight aria-hidden />
            </a>
          </div>
          {projects.isError && (
            <div className="workshop-home-frame__notice" role="alert">
              <span>暂时无法读取最近项目</span>
              <button onClick={() => void projects.refetch()}>重新加载</button>
            </div>
          )}
          {projects.isPending ? (
            <div
              className="workshop-home-frame__grid"
              aria-label="正在读取项目"
              aria-busy="true"
            >
              {[0, 1, 2].map((i) => (
                <div className="workshop-home-frame__skeleton" key={i} />
              ))}
            </div>
          ) : recent.length ? (
            <div className="workshop-home-frame__grid">
              {recent.map((project) => (
                <article
                  className="workshop-home-frame__project"
                  key={project.id}
                >
                  <button
                    className="workshop-home-frame__cover"
                    aria-label={`打开 ${project.title}`}
                    onClick={() =>
                      window.location.assign(
                        `/apps/audio-annotation/projects/${encodeURIComponent(project.id)}`,
                      )
                    }
                  >
                    <ProjectCoverPreview
                      namespace="audio"
                      projectId={project.id}
                      title={project.title}
                      preview={project.preview}
                    />
                  </button>
                  <div className="workshop-home-frame__project-copy">
                    <div>
                      <h3>
                        <a
                          href={`/apps/audio-annotation/projects/${encodeURIComponent(project.id)}`}
                        >
                          {project.title}
                        </a>
                      </h3>
                      <p className="workshop-home-frame__metadata">
                        {formatDuration(project.duration_ms)} ·{" "}
                        {project.segment_count} 个片段
                      </p>
                      <time dateTime={project.updated_at}>
                        {relativeTime(project.updated_at)}
                      </time>
                    </div>
                    <a
                      className="workshop-home-frame__continue"
                      href={`/apps/audio-annotation/projects/${encodeURIComponent(project.id)}`}
                    >
                      继续标注
                      <ArrowRight aria-hidden />
                    </a>
                  </div>
                </article>
              ))}
            </div>
          ) : (
            !projects.isError && (
              <div className="workshop-home-frame__empty">
                <FolderOpen aria-hidden />
                <h3>这里将展示你的创作项目</h3>
                <p>
                  {writable
                    ? "从上方开始，留下你的第一份创作。"
                    : "可以访问的内容会显示在这里。"}
                </p>
              </div>
            )
          )}
        </section>
      </WorkshopHomeFrame>
      {dialog && (
        <Suspense fallback={<p role="status">正在打开录音选择…</p>}>
          <ProjectDialog
            open
            imported={null}
            onClose={() => setDialog(false)}
            onCreated={(project) => {
              void client.invalidateQueries({
                queryKey: audioAnnotationQueryKeys.projects,
              });
              window.location.assign(
                `/apps/audio-annotation/projects/${encodeURIComponent(project.id)}`,
              );
            }}
          />
        </Suspense>
      )}
    </>
  );
}
export default function AudioHome(props: CoreHomeProps) {
  return (
    <AccountAccessProvider
      userId={props.account.id}
      permissions={props.account.permissions}
    >
      <HomeContent {...props} />
    </AccountAccessProvider>
  );
}
