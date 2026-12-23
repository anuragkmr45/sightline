import { sourceURL } from '../lib/site';

export default function ProjectLinks() {
  return (
    <span class="inline-flex flex-wrap items-center gap-x-3 text-xs">
      <a class="underline underline-offset-4" href="/notices.html" target="_blank" rel="noopener noreferrer">Credits and licenses</a>
      {sourceURL && <a class="underline underline-offset-4" href={sourceURL} target="_blank" rel="noopener noreferrer">Source code</a>}
    </span>
  );
}
