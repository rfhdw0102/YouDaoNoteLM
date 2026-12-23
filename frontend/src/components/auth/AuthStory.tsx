import { Fragment, useRef, useState, useSyncExternalStore, type CSSProperties, type KeyboardEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  motion,
  useMotionTemplate,
  useMotionValue,
  useReducedMotion,
  useSpring,
  useTransform,
} from 'framer-motion';
import {
  BookOpen,
  ChevronLeft,
  ChevronRight,
  FileSpreadsheet,
  FileText,
  MessageSquareText,
  MousePointerClick,
  NotebookPen,
  Sparkles,
  type LucideIcon,
} from 'lucide-react';
import { cn } from '../../utils/cn';

interface StorySource {
  id: string;
  title: string;
  /** 来源定位信息（类型 · 位置） */
  meta: string;
  /** 来源原文摘录 */
  excerpt: string;
  /** 回答中引用该来源的句子片段 */
  answer: string;
  cite: number;
  icon: LucideIcon;
  /** 书脊色：沿用笔记本卡的身份色，不用于主操作 */
  spine: string;
}

/** 登录左侧品牌叙事里的演示来源。内容为固定产品叙事，不请求真实接口。 */
const STORY_SOURCES: StorySource[] = [
  {
    id: 'product-spec.md',
    title: 'product-spec.md',
    meta: '产品规格 · 第 2 节',
    excerpt: '新用户激活流程过长，是留存下降的主因。',
    answer: '建议优先缩短新用户激活路径',
    cite: 1,
    icon: FileText,
    spine: 'var(--color-rd-blue)',
  },
  {
    id: 'data-report.xlsx',
    title: 'data-report.xlsx',
    meta: '数据报表 · 漏斗第 3 步',
    excerpt: '付费转化漏斗在第 3 步出现明显断点。',
    answer: '并修复付费转化漏斗第 3 步的转化断点',
    cite: 2,
    icon: FileSpreadsheet,
    spine: 'var(--color-rd-teal)',
  },
  {
    id: 'youdao-note',
    title: 'YoudaoNoteLM',
    meta: '综合笔记 · 5 条建议',
    excerpt: '基于 3 个来源整理出 5 个可执行建议。',
    answer: '5 条可执行建议已按优先级汇总在笔记中',
    cite: 3,
    icon: NotebookPen,
    spine: '#6E56CF',
  },
];

const TILT_SPRING = { stiffness: 160, damping: 24, mass: 0.5 };

/** 仅在可悬停的精细指针设备上启用倾斜与光斑跟随。 */
function useFinePointer() {
  return useSyncExternalStore(
    (onChange) => {
      const query = window.matchMedia('(hover: hover) and (pointer: fine)');
      query.addEventListener('change', onChange);
      return () => query.removeEventListener('change', onChange);
    },
    () => window.matchMedia('(hover: hover) and (pointer: fine)').matches,
    () => false,
  );
}

interface StoryCitationProps {
  index: number;
  title: string;
  active: boolean;
  onPreview: () => void;
  onPreviewEnd: () => void;
  onSelect: () => void;
}

/** 回答内联引用标号：hover / focus 预览对应来源，点击锁定。 */
function StoryCitation({ index, title, active, onPreview, onPreviewEnd, onSelect }: StoryCitationProps) {
  return (
    <button
      type="button"
      aria-label={`引用 ${index}：${title}`}
      onMouseEnter={onPreview}
      onMouseLeave={onPreviewEnd}
      onFocus={onPreview}
      onBlur={onPreviewEnd}
      onClick={(e) => {
        e.stopPropagation();
        onSelect();
      }}
      className={cn(
        'mx-0.5 inline-grid h-[20px] min-w-[20px] -translate-y-px place-items-center rounded-[6px] px-1 align-middle',
        'font-mono text-[10px] font-semibold leading-none transition-colors duration-150 motion-reduce:transition-none',
        'cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-rd-blue',
        active
          ? 'bg-rd-blue text-white ring-[3px] ring-rd-blue/15'
          : 'bg-rd-blue-soft text-rd-blue hover:bg-rd-blue hover:text-white',
      )}
    >
      {index}
    </button>
  );
}

/** 登录左侧品牌叙事 + 可交互的资料证据预览（纯 CSS / Lucide，无新增图片）。 */
export default function AuthStory() {
  const navigate = useNavigate();
  const reduceMotion = useReducedMotion();
  const finePointer = useFinePointer();
  const canTilt = finePointer && !reduceMotion;

  const [selected, setSelected] = useState(0);
  const [hovered, setHovered] = useState<number | null>(null);
  const preview = hovered ?? selected;

  const stageRef = useRef<HTMLDivElement>(null);
  const cardRefs = useRef<(HTMLButtonElement | null)[]>([]);

  const pointerX = useMotionValue(0);
  const pointerY = useMotionValue(0);
  const rotateX = useSpring(useTransform(pointerY, [-1, 1], [-3.4, 3.4]), TILT_SPRING);
  const rotateY = useSpring(useTransform(pointerX, [-1, 1], [4.2, -4.2]), TILT_SPRING);
  const glowX = useTransform(pointerX, [-1, 1], [12, 88]);
  const glowY = useTransform(pointerY, [-1, 1], [6, 94]);
  const haloX = useTransform(pointerX, [-1, 1], [14, -14]);
  const haloY = useTransform(pointerY, [-1, 1], [10, -10]);
  const spotlight = useMotionTemplate`radial-gradient(360px circle at ${glowX}% ${glowY}%, color-mix(in srgb, var(--color-rd-blue) 12%, transparent), transparent 72%)`;
  const [spotOn, setSpotOn] = useState(false);

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!canTilt || (e.pointerType !== 'mouse' && e.pointerType !== 'pen')) return;
    const rect = stageRef.current?.getBoundingClientRect();
    if (!rect || rect.width === 0 || rect.height === 0) return;
    const nx = Math.max(-1, Math.min(1, ((e.clientX - rect.left) / rect.width) * 2 - 1));
    const ny = Math.max(-1, Math.min(1, ((e.clientY - rect.top) / rect.height) * 2 - 1));
    pointerX.set(nx);
    pointerY.set(ny);
    if (!spotOn) setSpotOn(true);
  };

  const handlePointerLeave = () => {
    pointerX.set(0);
    pointerY.set(0);
    setSpotOn(false);
  };

  const endPreview = (index: number) => {
    setHovered((current) => (current === index ? null : current));
  };

  const stepSource = (delta: number) => {
    setHovered(null);
    setSelected((current) => (current + delta + STORY_SOURCES.length) % STORY_SOURCES.length);
  };

  const focusSource = (index: number) => {
    const next = (index + STORY_SOURCES.length) % STORY_SOURCES.length;
    setHovered(null);
    setSelected(next);
    cardRefs.current[next]?.focus();
  };

  const handleCardKeyDown = (e: KeyboardEvent<HTMLButtonElement>, index: number) => {
    if (e.key === 'ArrowRight' || e.key === 'ArrowDown') {
      e.preventDefault();
      focusSource(index + 1);
    } else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') {
      e.preventDefault();
      focusSource(index - 1);
    } else if (e.key === 'Home') {
      e.preventDefault();
      focusSource(0);
    } else if (e.key === 'End') {
      e.preventDefault();
      focusSource(STORY_SOURCES.length - 1);
    }
  };

  return (
    <section className="relative flex flex-col justify-center overflow-hidden bg-rd-rail px-5 py-10 sm:px-10 lg:px-12 lg:py-12 xl:px-14">
      {/* 背景：点阵网格 + 品牌蓝光晕（随指针轻微视差） */}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 opacity-50"
        style={{
          backgroundImage: 'radial-gradient(var(--color-rd-line-strong) 1px, transparent 1px)',
          backgroundSize: '22px 22px',
          maskImage: 'radial-gradient(ellipse 72% 62% at 58% 46%, black 8%, transparent 76%)',
          WebkitMaskImage: 'radial-gradient(ellipse 72% 62% at 58% 46%, black 8%, transparent 76%)',
        }}
      />
      <motion.div
        aria-hidden
        className="pointer-events-none absolute -right-32 -top-32 h-[520px] w-[520px] rounded-full"
        style={{
          background:
            'radial-gradient(circle, color-mix(in srgb, var(--color-rd-blue) 22%, transparent), transparent 68%)',
          x: canTilt ? haloX : 0,
          y: canTilt ? haloY : 0,
        }}
      />
      <div
        aria-hidden
        className="pointer-events-none absolute -bottom-40 -left-24 h-[420px] w-[420px] rounded-full"
        style={{
          background:
            'radial-gradient(circle, color-mix(in srgb, var(--color-rd-teal) 12%, transparent), transparent 70%)',
        }}
      />

      <div className="relative mx-auto flex w-full max-w-[600px] flex-col xl:max-w-[620px]">
        <motion.button
          type="button"
          onClick={() => navigate('/')}
          initial={reduceMotion ? false : { opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: reduceMotion ? 0 : 0.24, ease: [0.22, 1, 0.36, 1] }}
          className="mb-9 flex w-fit cursor-pointer items-center gap-2.5 rounded-lg focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-rd-blue"
          aria-label="回到首页"
        >
          <span className="flex h-8 w-8 items-center justify-center rounded-[10px] bg-rd-blue text-white shadow-[0_2px_8px_rgba(26,115,232,0.28)]">
            <BookOpen size={17} />
          </span>
          <span className="font-display text-[17px] font-bold tracking-[-0.01em] text-rd-ink">YoudaoNoteLM</span>
        </motion.button>

        <motion.h1
          initial={reduceMotion ? false : { opacity: 0, y: 10 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: reduceMotion ? 0 : 0.32, ease: [0.22, 1, 0.36, 1], delay: reduceMotion ? 0 : 0.04 }}
          className="relative mb-3.5 font-display text-[clamp(2rem,3.3vw,3.25rem)] font-bold leading-[1.14] tracking-[-0.035em] text-rd-ink"
        >
          让资料成为
          <br />
          可对话的知识。
        </motion.h1>
        <motion.p
          initial={reduceMotion ? false : { opacity: 0, y: 10 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: reduceMotion ? 0 : 0.32, ease: [0.22, 1, 0.36, 1], delay: reduceMotion ? 0 : 0.1 }}
          className="relative mb-8 max-w-[44ch] text-[15px] leading-[1.75] text-rd-ink-2"
        >
          把 PDF、网页与笔记放在一起，让每个回答都能回到原文。
        </motion.p>

        {/* 交互舞台：指针倾斜 + 光斑跟随；卡片 / 引用 / 答案联动 */}
        <motion.div
          initial={reduceMotion ? false : { opacity: 0, y: 14 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: reduceMotion ? 0 : 0.4, ease: [0.22, 1, 0.36, 1], delay: reduceMotion ? 0 : 0.16 }}
          className="relative"
        >
          <div
            ref={stageRef}
            onPointerMove={handlePointerMove}
            onPointerLeave={handlePointerLeave}
            onPointerCancel={handlePointerLeave}
            className="relative [perspective:1400px]"
          >
            <motion.div
              aria-hidden
              className="pointer-events-none absolute -inset-6 rounded-[28px] transition-opacity duration-300 motion-reduce:transition-none"
              style={{ background: spotlight, opacity: spotOn && !reduceMotion ? 1 : 0 }}
            />
            <motion.div
              className="relative"
              style={{
                rotateX: canTilt ? rotateX : 0,
                rotateY: canTilt ? rotateY : 0,
              }}
            >
              <div className="mb-2.5 flex">
                <span className="inline-flex items-center gap-2 rounded-full border border-rd-line bg-rd-sheet px-3 py-1.5 text-[12px] text-rd-ink-2 shadow-[0_1px_2px_rgba(19,23,34,0.04)]">
                  <span className="grid h-5 w-5 place-items-center rounded-full bg-rd-blue-soft text-rd-blue" aria-hidden>
                    <MessageSquareText size={11} />
                  </span>
                  <span className="font-mono text-[9.5px] uppercase tracking-[0.12em] text-rd-muted">提问</span>
                  <span className="text-rd-ink">新用户为什么留存下降？</span>
                </span>
              </div>

              <div className="relative rounded-[18px] border border-rd-line bg-rd-sheet p-4 shadow-[var(--rd-shadow)] sm:p-5">
                <div className="mb-2.5 flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <span
                      className="grid h-6 w-6 place-items-center rounded-[8px] bg-rd-blue text-white"
                      aria-hidden
                    >
                      <Sparkles size={13} />
                    </span>
                    <span className="font-display text-[13px] font-semibold tracking-[-0.01em] text-rd-ink">
                      YoudaoNoteLM
                    </span>
                    <span className="hidden text-[11px] text-rd-muted sm:inline">的回答</span>
                  </div>
                  <span className="inline-flex items-center gap-1.5 whitespace-nowrap rounded-full border border-rd-line bg-rd-rail px-2 py-0.5 font-mono text-[9.5px] text-rd-muted">
                    <span className="h-1.5 w-1.5 rounded-full bg-rd-teal" aria-hidden />
                    3 个来源
                  </span>
                </div>

                <p className="text-[13.5px] leading-[1.95] tracking-[-0.005em] text-rd-ink-2 sm:text-[14.5px]">
                  {STORY_SOURCES.map((source, index) => (
                    <Fragment key={source.id}>
                      <span
                        className={cn(
                          'rounded-[4px] transition-colors duration-150 motion-reduce:transition-none',
                          preview === index && 'bg-rd-blue-soft text-rd-ink',
                        )}
                      >
                        {source.answer}
                        <StoryCitation
                          index={source.cite}
                          title={source.title}
                          active={preview === index}
                          onPreview={() => setHovered(index)}
                          onPreviewEnd={() => endPreview(index)}
                          onSelect={() => setSelected(index)}
                        />
                      </span>
                      {index === STORY_SOURCES.length - 1 ? '。' : '；'}
                    </Fragment>
                  ))}
                </p>
              </div>

              <div
                className="mt-2.5 grid grid-cols-1 gap-2.5 sm:grid-cols-3"
                role="group"
                aria-label="来源材料"
              >
                {STORY_SOURCES.map((source, index) => {
                  const active = preview === index;
                  const Icon = source.icon;
                  return (
                    <motion.button
                      key={source.id}
                      ref={(node) => {
                        cardRefs.current[index] = node;
                      }}
                      type="button"
                      aria-pressed={selected === index}
                      initial={reduceMotion ? false : { opacity: 0, y: 12 }}
                      animate={{
                        opacity: 1,
                        y: reduceMotion ? 0 : active ? -4 : 0,
                        scale: reduceMotion ? 1 : active ? 1.02 : 1,
                      }}
                      whileTap={reduceMotion ? undefined : { scale: active ? 1.0 : 0.985 }}
                      transition={
                        reduceMotion
                          ? { duration: 0 }
                          : { type: 'spring', stiffness: 280, damping: 26, mass: 0.6 }
                      }
                      onClick={() => setSelected(index)}
                      onMouseEnter={() => setHovered(index)}
                      onMouseLeave={() => endPreview(index)}
                      onFocus={() => setHovered(index)}
                      onBlur={() => endPreview(index)}
                      onKeyDown={(e) => handleCardKeyDown(e, index)}
                      style={{ '--rd-spine': source.spine, zIndex: active ? 10 : 1 } as CSSProperties}
                      className={cn(
                        'rd-spine group relative flex w-full cursor-pointer items-start gap-3 rounded-[14px] border bg-rd-sheet p-3 text-left sm:block sm:p-3.5',
                        'transition-[border-color,box-shadow] duration-200 ease-out motion-reduce:transition-none',
                        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-rd-blue',
                        active
                          ? 'border-rd-blue shadow-[var(--rd-shadow)]'
                          : 'border-rd-line hover:border-rd-line-strong',
                      )}
                    >
                      <span
                        className="flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-[9px] transition-colors duration-200 motion-reduce:transition-none sm:mb-2.5"
                        style={{
                          backgroundColor: active
                            ? source.spine
                            : `color-mix(in srgb, ${source.spine} 12%, var(--color-rd-sheet))`,
                          color: active ? '#fff' : source.spine,
                        }}
                        aria-hidden
                      >
                        <Icon size={15} />
                      </span>

                      <span className="block min-w-0 flex-1">
                        <span className="flex items-center justify-between gap-2">
                          <span className="block truncate font-mono text-[11px] font-semibold text-rd-ink">
                            {source.title}
                          </span>
                          <span
                            className={cn(
                              'inline-grid h-5 min-w-5 flex-shrink-0 place-items-center rounded-[6px] px-1',
                              'font-mono text-[10px] font-semibold transition-colors duration-150 motion-reduce:transition-none',
                              active ? 'bg-rd-blue text-white' : 'bg-rd-blue-soft text-rd-blue',
                            )}
                          >
                            {source.cite}
                          </span>
                        </span>
                        <span
                          className={cn(
                            'mt-1 block text-[11.5px] leading-[1.6] transition-colors duration-150 motion-reduce:transition-none',
                            active ? 'text-rd-ink' : 'text-rd-ink-2',
                          )}
                        >
                          {source.excerpt}
                        </span>
                        <span
                          className={cn(
                            'mt-2 flex items-center gap-1.5 truncate font-mono text-[9.5px] uppercase tracking-[0.08em] transition-colors duration-150 motion-reduce:transition-none',
                            active ? 'text-rd-blue' : 'text-rd-muted',
                          )}
                        >
                          <span
                            className="h-1 w-1 flex-shrink-0 rounded-full"
                            style={{ backgroundColor: source.spine }}
                            aria-hidden
                          />
                          {source.meta}
                        </span>
                      </span>
                    </motion.button>
                  );
                })}
              </div>

              <div className="mt-3 flex items-center justify-between gap-2">
                <p className="flex min-w-0 items-center gap-1.5 text-[11px] text-rd-muted">
                  <MousePointerClick size={12} className="flex-shrink-0 text-rd-blue" aria-hidden />
                  <span className="truncate">点击卡片或引用标号，联动查看来源</span>
                </p>
                <div className="flex flex-shrink-0 items-center gap-0.5">
                  <button
                    type="button"
                    aria-label="上一个来源"
                    onClick={() => stepSource(-1)}
                    className="grid h-7 w-7 cursor-pointer place-items-center rounded-lg text-rd-muted transition-colors hover:bg-rd-hover hover:text-rd-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-rd-blue"
                  >
                    <ChevronLeft size={15} />
                  </button>
                  <span className="w-9 text-center font-mono text-[10.5px] tabular-nums text-rd-muted">
                    {preview + 1} / {STORY_SOURCES.length}
                  </span>
                  <button
                    type="button"
                    aria-label="下一个来源"
                    onClick={() => stepSource(1)}
                    className="grid h-7 w-7 cursor-pointer place-items-center rounded-lg text-rd-muted transition-colors hover:bg-rd-hover hover:text-rd-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-rd-blue"
                  >
                    <ChevronRight size={15} />
                  </button>
                </div>
              </div>
            </motion.div>
          </div>

          <p className="sr-only" role="status" aria-live="polite" aria-atomic="true">
            当前来源 {selected + 1}：{STORY_SOURCES[selected].title}。{STORY_SOURCES[selected].excerpt}
          </p>
        </motion.div>
      </div>
    </section>
  );
}
