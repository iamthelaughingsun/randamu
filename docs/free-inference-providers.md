# Бесплатные провайдеры инференса

Подборка сервисов, которые дают бесплатный доступ к LLM-инференсу, с акцентом на те, где квота
сбрасывается ежедневно. Актуально на декабрь 2026; лимиты меняются часто, перед использованием
проверяйте официальные страницы из ссылок.

> Важно для пула ключей randomu: бесплатные квоты считаются на **аккаунт, проект или
> организацию**, а не на отдельный API-ключ. Несколько ключей из одного аккаунта не умножают
> лимит.

## Ежедневный сброс квоты

| Сервис | Что бесплатно | Лимиты free-tier | Сброс |
|---|---|---|---|
| [Google Gemini](https://aistudio.google.com/docs/rate-limits) (AI Studio) | Free tier, без карты | RPM/TPM/RPD зависят от модели; единой таблицы Google больше не публикует, значения видны в AI Studio | RPD — в полночь по Тихоокеанскому времени |
| [Groq](https://console.groq.com/docs/rate-limits) | Free plan, без карты | На модель: 10 RPM, 100 RPD, 8K TPM, 200K TPD (gpt-oss-120b/20b, qwen3.8-27b) | RPD/TPD, сутки |
| [Cloudflare Workers AI](https://developers.cloudflare.com/workers-ai/platform/pricing/) | Workers Free | 10 000 neurons/день на всё (~сотни тысяч токенов) | 00:00 UTC |
| [OpenRouter](https://openrouter.ai/docs/api-reference/limits) | Модели с суффиксом `:free` | 20 RPM, 50 RPD; 1000 RPD после $10 покупок за всё время | Полночь UTC |
| [ModelScope](https://modelscope.cn/docs/model-service/API-Inference/limits) | API-Inference | 2000 RPD суммарно, ≤500 RPD на модель; нужен Alibaba-аккаунт и верификация личности | Ежедневно, динамически |
| [SiliconFlow](https://docs.siliconflow.com/en/userguide/rate-limits/rate-limit-and-upgradation) | Постоянно бесплатные модели | ~100 RPD, лимиты TPM; нужна верификация личности | Ежедневно |
| [SambaNova](https://docs.sambanova.ai/docs/en/models/rate-limits) | Free tier | RPM/RPD/TPD по каждой модели (для gpt-oss-120b сообщается 20 RPM / 20 RPD / 200K TPD) | Ежедневно |
| Aion Labs | Постоянный free tier | 15 RPM, 20K TPD; карта для верификации, но не списывается | Ежедневно |
| CLōD | Постоянный free tier | 50 RPD, 200K TPD, без карты | Ежедневно |
| Inpherio | Постоянный free tier | 25 RPD, 20K TPD; email + 2FA | Ежедневно |
| Vaaya | Постоянный free tier | 30 RPM, 200K TPD; GitHub-аккаунт старше 90 дней | Полночь IST (18:30 UTC) |

Каталог с регулярно обновляемыми ссылками на такие free-tier'ы:
[mnfst/awesome-free-llm-apis](https://github.com/mnfst/awesome-free-llm-apis).

## Бесплатно, но без суточного сброса

- **OVHcloud AI Endpoints** — анонимно, без регистрации: 2 RPM на IP на модель, 20+ open-weight
  моделей в ЕС.
- **Kilo Code** — бесплатный пул моделей без ключа: 200 запросов/час на IP.
- **LLM7.io** — keyless-доступ к `turbo`-моделям, лимиты не публикуются.
- **Z AI / Zhipu** — бесплатные Flash-модели (GLM-4.7-Flash, GLM-4.6V-Flash), 1 параллельный
  запрос, без суточной цифры.
- **NVIDIA NIM** — бесплатно участникам Developer Program, лимиты не публикуются
  (на практике ~40 RPM).
- **Gemini Live API** — free tier: 5 RPM, 65K TPM, для части Live-моделей есть RPD и лимит
  одновременных сессий.

## Разовые кредиты и месячные лимиты

- **Mistral** — Free-план с месячным кредитом на API.
- **Hugging Face** — $0.10 кредитов в месяц на Inference Providers (PRO — $2).
- **Cohere** — trial-ключ: 1000 вызовов/месяц, non-commercial.
- **Cerebras** — $5 trial-кредитов на 30 дней после привязки карты.
- **Vercel AI Gateway** — $5/месяц на Free/Hobby.
- **Runcrate** — бесплатный allowance, сбрасывается раз в неделю (понедельник).
- **GitHub Models** — сервис полностью закрыт 30 июля 2026.
- **Together AI** — постоянного free-tier сейчас нет, только кредиты/платные лимиты.
- **xAI** — стабильного free-tier нет, только промо-кредиты.

## На что смотреть перед подключением

1. **Сброс ≠ суточный.** У части сервисов лимит минутный/часовой (OVH, Kilo) или недельный
   (Runcrate), а trial-кредиты не возобновляются.
2. **Квота на аккаунт, а не на ключ.** Для пула в randomu это значит, что 10 ключей одного
   аккаунта дадут ту же квоту, что один.
3. **Данные.** Gemini free-tier может использовать промпты для улучшения продуктов (кроме
   EEA/UK/CH); OpenRouter предупреждает, что бесплатные провайдеры могут логировать промпты
   для обучения.
4. **Условия использования.** У Cohere trial запрещён коммерческий use, у ModelScope и
   SiliconFlow требуется верификация личности, у части сервисов — карта при регистрации.
5. **Формат API.** Gemini нативный, почти все остальные — OpenAI-совместимые.

## Отношение к randomu

randomu сейчас проксирует только Gemini-протокол. Чтобы использовать остальные сервисы как
пул, нужен слой провайдеров-адаптеров: OpenAI-совместимый upstream и трансляция запросов
(например, для Groq, Cloudflare, OpenRouter). Тогда один `rmu_` ключ сможет ротировать и
Gemini, и другие бэкенды.
