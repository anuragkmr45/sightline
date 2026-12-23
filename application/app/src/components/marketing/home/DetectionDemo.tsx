import { type Component, For, onCleanup, onMount } from 'solid-js';
import { gsap } from 'gsap';
import { revealOnEnter } from '../effects/revealOnEnter';

const BOUNDING_BOXES = [
  {
    label: 'Worker A',
    state: 'No hard hat',
    confidence: '96%',
    top: '19.5%',
    left: '28.5%',
    width: '10%',
    height: '45%',
    tone: 'critical',
  },
  {
    label: 'Worker B',
    state: 'No safety vest',
    confidence: '92%',
    top: '15.5%',
    left: '69%',
    width: '10%',
    height: '42.5%',
    tone: 'warning',
  },
];

const STATS = [
  { value: '02', label: 'People detected' },
  { value: '02', label: 'PPE alerts' },
  { value: '01', label: 'Camera' },
];

const INCIDENTS = [
  { tone: 'red', label: 'Worker A', value: 'No hard hat' },
  { tone: 'amber', label: 'Worker B', value: 'No safety vest' },
  { tone: 'cyan', label: 'Camera', value: 'Aisle 1 · 12:03:25' },
];

const DetectionDemo: Component = () => {
  let sectionRef!: HTMLElement;

  onMount(() => {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;

    let cleanupReveal = () => {};
    let cleanupBoxes = () => {};
    const ctx = gsap.context(() => {
      cleanupReveal = revealOnEnter({
        scope: sectionRef,
        selector: '.v3-detection-reveal',
        start: 'top 84%',
        y: 34,
        stagger: 0.1,
        duration: 0.82,
      });

      cleanupBoxes = revealOnEnter({
        scope: sectionRef,
        selector: '.v3-detection-box',
        trigger: sectionRef.querySelector('.v3-detection-viewer'),
        start: 'top 82%',
        y: 0,
        stagger: 0.12,
        duration: 0.62,
        ease: 'power2.out',
      });
    }, sectionRef);

    onCleanup(() => {
      cleanupReveal();
      cleanupBoxes();
      ctx.revert();
    });
  });

  return (
    <section ref={sectionRef} class="v3-section v3-detection-section">
      <div class="v3-section-head v3-detection-reveal">
        <span class="v3-eyebrow">Simulated detection</span>
        <h2 class="v3-section-title">Review safety alerts in the original frame.</h2>
        <p class="v3-section-lead">
          This example uses an AI-generated warehouse scene and sample scores to show how an operator reviews protective equipment alerts.
        </p>
      </div>

      <div class="v3-detection-shell">
        <div class="v3-detection-console v3-detection-reveal">
          <div class="v3-detection-console-head">
            <span>Evidence viewer</span>
            <span>Aisle 1</span>
          </div>

          <div class="v3-detection-viewer">
            <img
              src="/marketing/shots/warehouse-aisle.jpg"
              alt="Two workers in a warehouse aisle. The worker on the left has no hard hat and the worker on the right has no safety vest."
              loading="lazy"
              decoding="async"
            />
            <div class="v3-detection-scanline" />
            <div class="v3-detection-focus-lock" />

            <For each={BOUNDING_BOXES}>
              {(box) => (
                <div
                  class={`v3-detection-box is-${box.tone}`}
                  style={{
                    top: box.top,
                    left: box.left,
                    width: box.width,
                    height: box.height,
                  }}
                >
                  <div class="v3-detection-box-meta">
                    <span>{box.label}</span>
                    <span>{box.confidence}</span>
                  </div>
                  <div class="v3-detection-box-label">{box.state}</div>
                </div>
              )}
            </For>
          </div>

          <div class="v3-detection-rail">
            <For each={INCIDENTS}>
              {(incident) => (
                <div class={`v3-detection-chip is-${incident.tone}`}>
                  <span>{incident.label}</span>
                  <strong>{incident.value}</strong>
                </div>
              )}
            </For>
          </div>
        </div>

        <div class="v3-detection-sidebar v3-detection-reveal">
          <div class="v3-detection-stats">
            <For each={STATS}>
              {(stat) => (
                <div class="v3-detection-stat">
                  <strong>{stat.value}</strong>
                  <span>{stat.label}</span>
                </div>
              )}
            </For>
          </div>

          <div class="v3-detection-brief">
            <span class="v3-detection-brief-label">Incident summary</span>
            <h3>Two alerts in the warehouse aisle</h3>
            <p>
              An operator can compare each alert with the camera image before deciding whether to escalate.
            </p>
            <ul class="v3-detection-findings">
              <li>Worker A is wearing a vest but has no visible hard hat.</li>
              <li>Worker B is wearing a hard hat but has no visible safety vest.</li>
            </ul>
          </div>
        </div>
      </div>
    </section>
  );
};

export default DetectionDemo;
