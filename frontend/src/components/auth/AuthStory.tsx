import { useState, type CSSProperties, type KeyboardEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { motion, useReducedMotion } from 'framer-motion';
import { BookOpen, FileText, FileSpreadsheet, NotebookPen, type LucideIcon } from 'lucide-react';
import { cn } from '../../utils/cn';

interface StorySource {
  id: string;
  title: string;
  /** 来源定位信息（类型 · 位置） */
  meta: string;
  /** 来源原文摘录 */
  excerpt: string;
  cite: number;
  icon: LucideIcon;
  /** 图标块配色（类型身份色） */
  iconCls: 'file' | 'sheet' | 'note';
  /** 元信息圆点用书脊色 */
  spineHex: string;
}

/** 登录左侧品牌叙事里的演示来源。内容为固定产品叙事，不请求真实接口。 */
const STORY_SOURCES: StorySource[] = [
  {
    id: 'product-spec.md',
    title: 'product-spec.md',
    meta: '产品规格 · 第 2 节',
    excerpt: '新用户激活流程过长，是留存下降的主因。',
    cite: 1,
    icon: FileText,
    iconCls: 'file',
    spineHex: '#1A73E8',
  },
  {
    id: 'data-report.xlsx',
    title: 'data-report.xlsx',
    meta: '数据报表 · 漏斗第 3 步',
    excerpt: '付费转化漏斗在第 3 步出现明显断点。',
    cite: 2,
    icon: FileSpreadsheet,
    iconCls: 'sheet',
    spineHex: '#00897B',
  },
  {
    id: 'youdao-note',
    title: 'YoudaoNoteLM',
    meta: '综合笔记 · 5 条建议',
    excerpt: '基于 3 个来源整理出 5 个可执行建议。',
    cite: 3,
    icon: NotebookPen,
    iconCls: 'note',
    spineHex: '#6E56CF',
  },
];

/** 每张卡的固定散开位：位移 + 旋转。 */
const POSE = [
  { x: -4, y: 6, r: -7 },
  { x: 132, y: 72, r: 4 },
  { x: 34, y: 158, r: -2.5 },
];

/** 登录左侧品牌叙事 + 浮动卡牌式来源展示（点击切换当前卡）。 */
export default function AuthStory() {
  const navigate = useNavigate();
  const reduceMotion = useReducedMotion();
  const [active, setActive] = useState(0);

  const handleCardKeyDown = (e: KeyboardEvent<HTMLDivElement>, index: number) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      setActive(index);
    } else if (e.key === 'ArrowRight') {
      e.preventDefault();
      setActive((index + 1) % STORY_SOURCES.length);
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault();
      setActive((index - 1 + STORY_SOURCES.length) % STORY_SOURCES.length);
    }
  };

  return (
    <section className="relative flex flex-col justify-center overflow-hidden bg-rd-rail px-5 py-10 sm:px-10 lg:px-14 lg:py-12">
      {/* 背景：点阵网格 + 品牌蓝 / 青光晕 */}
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
      <div
        aria-hidden
        className="pointer-events-none absolute -right-32 -top-32 h-[520px] w-[520px] rounded-full"
        style={{
          background:
            'radial-gradient(circle, color-mix(in srgb, var(--color-rd-blue) 20%, transparent), transparent 68%)',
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

      <div className="relative mx-auto flex w-full max-w-[660px] flex-col">
        <motion.button
          type="button"
          onClick={() => navigate('/')}
          initial={reduceMotion ? false : { opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: reduceMotion ? 0 : 0.24, ease: [0.22, 1, 0.36, 1] }}
          className="mb-7 flex w-fit cursor-pointer items-center gap-2.5 rounded-lg focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-rd-blue"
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
          className="relative mb-2 max-w-[44ch] text-[15px] leading-[1.75] text-rd-ink-2"
        >
          把 PDF、网页与笔记放在一起，让每个回答都能回到原文。
        </motion.p>

        {/* 浮动卡牌舞台：三张卡同台叠放，点击切换当前卡 */}
        <div
          role="tablist"
          aria-label="示例来源，点击切换"
          className="relative h-[470px] w-full max-w-[660px]"
        >
          {STORY_SOURCES.map((source, index) => {
            const front = active === index;
            const pose = POSE[index];
            const Icon = source.icon;
            return (
              <div
                key={source.id}
                role="tab"
                aria-selected={front}
                tabIndex={0}
                onClick={() => {
                  if (!front) setActive(index);
                }}
                onKeyDown={(e) => handleCardKeyDown(e, index)}
                style={
                  {
                    transform: front
                      ? `translate(${pose.x}px, ${pose.y}px) rotate(0deg) scale(1.04)`
                      : `translate(${pose.x}px, ${pose.y}px) rotate(${pose.r}deg) scale(1)`,
                    zIndex: front ? 10 : index,
                    boxShadow: front
                      ? 'var(--rd-card-shadow-lg, 0 24px 60px rgba(19,23,34,0.16), 0 4px 10px rgba(19,23,34,0.06))'
                      : 'var(--rd-shadow)',
                    transition: reduceMotion ? 'none' : 'transform 0.5s cubic-bezier(.22,1,.36,1), box-shadow 0.5s cubic-bezier(.22,1,.36,1)',
                  } as CSSProperties
                }
                className={cn(
                  'absolute left-0 top-0 w-[360px] select-none rounded-[20px] border bg-rd-sheet p-6 min-h-[196px]',
                  'max-[1280px]:scale-[.9]',
                  front ? 'cursor-default border-rd-line' : 'cursor-pointer border-rd-line hover:border-[color-mix(in_srgb,var(--color-rd-blue)_40%,var(--color-rd-line))]',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-rd-blue',
                )}
              >
                {/* 纸页边：模拟一叠纸 */}
                <span
                  aria-hidden
                  className="absolute left-[26px] right-[26px] top-[61px] z-[-2] h-[10px] rounded-b-[10px] border border-t-0 border-rd-line bg-rd-sheet opacity-50 max-[1280px]:hidden"
                />
                <span
                  aria-hidden
                  className="absolute left-[26px] right-[26px] top-[70px] z-[-1] h-[10px] rounded-b-[10px] border border-t-0 border-rd-line bg-rd-sheet opacity-85 max-[1280px]:hidden"
                />

                <div className="mb-[13px] flex items-center gap-[11px]">
                  <span
                    aria-hidden
                    className={cn(
                      'flex h-[42px] w-[42px] flex-shrink-0 items-center justify-center rounded-[12px]',
                      source.iconCls === 'file' && 'bg-rd-blue-soft text-rd-blue',
                      source.iconCls === 'sheet' && 'bg-rd-teal-soft text-rd-teal',
                      source.iconCls === 'note' && 'bg-[#F0EBFF] text-[#7C5CD6] dark:bg-[#2A2240] dark:text-[#B9A5FF]',
                    )}
                  >
                    <Icon size={21} />
                  </span>
                  <span className="min-w-0 truncate font-mono text-[15px] font-semibold tracking-[-0.01em] text-rd-ink">
                    {source.title}
                  </span>
                  <span className="ml-auto inline-grid h-6 min-w-6 flex-shrink-0 place-items-center rounded-[7px] bg-rd-blue-soft px-1.5 font-mono text-[12px] font-semibold text-rd-blue">
                    {source.cite}
                  </span>
                </div>

                <p className="m-0 text-[15.5px] leading-[1.75] text-rd-ink-2">{source.excerpt}</p>

                <p className="mb-0 mt-[14px] flex items-center gap-[7px] font-mono text-[11px] tracking-[0.06em] text-rd-muted">
                  <span
                    aria-hidden
                    className="h-[5px] w-[5px] flex-shrink-0 rounded-full"
                    style={{ backgroundColor: source.spineHex }}
                  />
                  {source.meta}
                </p>
              </div>
            );
          })}

          {/* 圆点指示器：左下方，当前项为蓝色胶囊 */}
          <div className="absolute bottom-[-36px] left-[4px] flex gap-2">
            {STORY_SOURCES.map((source, index) => (
              <button
                key={source.id}
                type="button"
                aria-label={`显示第 ${index + 1} 张来源卡`}
                onClick={() => setActive(index)}
                className={cn(
                  'm-0 h-2 cursor-pointer rounded-full border-0 p-0 transition-all duration-200',
                  active === index ? 'w-5 bg-rd-blue' : 'w-2 bg-rd-line-strong',
                )}
              />
            ))}
          </div>
          <span aria-hidden className="absolute bottom-[-34px] right-0 text-[11.5px] text-rd-muted">
            点击卡片切换
          </span>
        </div>
      </div>
    </section>
  );
}
