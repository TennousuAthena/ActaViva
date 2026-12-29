import openai from '@lobehub/icons-static-svg/icons/openai.svg';
import claude from '@lobehub/icons-static-svg/icons/claude.svg';
import gemini from '@lobehub/icons-static-svg/icons/gemini.svg';
import deepseek from '@lobehub/icons-static-svg/icons/deepseek.svg';
import qwen from '@lobehub/icons-static-svg/icons/qwen.svg';
import kimi from '@lobehub/icons-static-svg/icons/kimi.svg';
import omlx from '@lobehub/icons-static-svg/icons/omlx.svg';
import ollama from '@lobehub/icons-static-svg/icons/ollama.svg';
import lmstudio from '@lobehub/icons-static-svg/icons/lmstudio.svg';
import vllm from '@lobehub/icons-static-svg/icons/vllm.svg';
import llamacpp from './brands/llamacpp.svg';
import sglang from './brands/sglang.svg';
import { tr } from './site';

const groups = [
  {
    title: tr('云端服务', '雲端服務', 'Cloud providers'),
    logos: [
      ['OpenAI', openai], ['Claude', claude], ['Gemini', gemini],
      ['DeepSeek', deepseek], ['Qwen', qwen], ['Kimi', kimi],
    ],
  },
  {
    title: tr('本地与自托管', '本機與自行架設', 'Local and self-hosted'),
    logos: [
      ['oMLX', omlx], ['llama.cpp', llamacpp], ['SGLang', sglang],
      ['Ollama', ollama], ['LM Studio', lmstudio], ['vLLM', vllm],
    ],
  },
] as const;

export function Providers() {
  return <div class="providers">
    {groups.map(({ title, logos }) => <div key={title}>
      <h3>{title}</h3>
      <ul>{logos.map(([name, src]) =>
        <li key={name}><img width="28" height="28" src={src} alt="" />{name}</li>
      )}</ul>
    </div>)}
  </div>;
}
