import type { MailAccount, MailMessage } from './types'

// Демонстрационные данные первого экрана. Настоящий список придёт из API,
// когда появится кэш и синхронизация; до этого экран честно помечен «Демо».

const now = Date.now()

/** Время письма: сколько минут назад оно пришло. */
function ago(minutes: number): string {
  return new Date(now - minutes * 60_000).toISOString()
}

export const demoAccounts: MailAccount[] = [
  {
    id: 'service-a',
    name: 'Сервис A',
    address: 'user@example.org',
    colorClass: 'account-red'
  },
  {
    id: 'service-c',
    name: 'Сервис C',
    address: 'user@example.org',
    colorClass: 'account-orange'
  },
  {
    id: 'corp',
    name: 'Работа',
    address: 'user@example.org',
    colorClass: 'account-corp'
  }
]

export const demoMessages: MailMessage[] = [
  {
    id: 'm-github',
    accountId: 'service-a',
    folderId: 'service-a:inbox',
    fromName: 'GitHub',
    fromAddress: 'notifications@github.com',
    subject: 'PR #142: модульные границы в internal/api',
    snippet:
      'Коллега, посмотри правки: api перестал тянуть sync, проверка импортов в checkdeps зелёная.',
    at: ago(24),
    unread: true,
    starred: true,
    hasAttachment: false
  },
  {
    id: 'm-maria',
    accountId: 'corp',
    folderId: 'corp:inbox',
    fromName: 'Пользователь',
    fromAddress: 'user@example.org',
    subject: 'Ревью архитектуры: серверный санитайзер',
    snippet:
      'Приложила замечания по allow-list тегов и атрибутов. Главный вопрос — что делаем с data: в картинках.',
    at: ago(41),
    unread: true,
    starred: false,
    hasAttachment: true
  },
  {
    id: 'm-service-c-summary',
    accountId: 'service-c',
    folderId: 'service-c:inbox',
    fromName: 'Сервис C Почта',
    fromAddress: 'team@mail.example.org',
    subject: 'Сводка за неделю: 42 письма, 6 важных',
    snippet: 'Собрали письма, которые вы не открыли. Внутри — рассылки и два счёта.',
    at: ago(68),
    unread: true,
    starred: false,
    hasAttachment: false
  },
  {
    id: 'm-ivan',
    accountId: 'corp',
    folderId: 'corp:inbox',
    fromName: 'Пользователь',
    fromAddress: 'user@example.org',
    subject: 'План на неделю и демо в четверг',
    snippet:
      'Предлагаю в четверг показать список и темы, а хранилище и синк оставить на следующую неделю.',
    at: ago(152),
    unread: true,
    starred: false,
    hasAttachment: false
  },
  {
    id: 'm-service-e',
    accountId: 'service-a',
    folderId: 'service-a:inbox',
    fromName: 'Сервис E',
    fromAddress: 'comments@example.org',
    subject: 'Комментарий к макету «Почта v2»',
    snippet: 'Мария оставила комментарий: «В тёмной теме аватар ящика слишком яркий».',
    at: ago(214),
    unread: true,
    starred: false,
    hasAttachment: false
  },
  {
    id: 'm-notion',
    accountId: 'service-a',
    folderId: 'service-a:inbox',
    fromName: 'Notion',
    fromAddress: 'team@example.org',
    subject: 'Что нового в рабочем пространстве',
    snippet: 'Дайджест изменений за месяц: базы, шаблоны и быстрый поиск.',
    at: ago(260),
    unread: false,
    starred: false,
    hasAttachment: false
  },
  {
    id: 'm-service-o',
    accountId: 'service-c',
    folderId: 'service-c:inbox',
    fromName: 'Сервис O',
    fromAddress: 'noreply@example.org',
    subject: 'Заказ №4821 отправлен',
    snippet: 'Курьер привезёт сегодня с 18:00 до 22:00. Номер отправления внутри.',
    at: ago(60 * 5),
    unread: false,
    starred: false,
    hasAttachment: true
  },
  {
    id: 'm-hr',
    accountId: 'corp',
    folderId: 'corp:inbox',
    fromName: 'Отдел кадров',
    fromAddress: 'hr@example.org',
    subject: 'Опрос вовлечённости — 5 минут',
    snippet: 'Анонимный опрос до пятницы. Результаты разберём на общей встрече.',
    at: ago(60 * 26),
    unread: false,
    starred: false,
    hasAttachment: true
  },
  {
    id: 'm-service-t',
    accountId: 'service-c',
    folderId: 'service-c:inbox',
    fromName: 'Тинькофф',
    fromAddress: 'info@example.org',
    subject: 'Списание 1 290 ₽',
    snippet: 'Оплата в «Кофемании». Баланс и лимиты можно посмотреть в приложении.',
    at: ago(60 * 31),
    unread: false,
    starred: true,
    hasAttachment: false
  },
  {
    id: 'm-digest',
    accountId: 'service-a',
    folderId: 'service-a:inbox',
    fromName: 'Дайджест',
    fromAddress: 'digest@example.org',
    subject: 'Пятничная подборка: 10 статей о Go',
    snippet: 'Планировщики, профилирование и один разбор пакета sync из стандартной библиотеки.',
    at: ago(60 * 34),
    unread: false,
    starred: false,
    hasAttachment: false
  },
  {
    id: 'm-travel',
    accountId: 'service-c',
    folderId: 'service-c:inbox',
    fromName: 'Сервис C Путешествия',
    fromAddress: 'travel@example.org',
    subject: 'Электронные билеты: Москва — Казань',
    snippet: 'Поезд 070А, вагон 6, место 14. Билеты приложены, регистрация не нужна.',
    at: ago(60 * 52),
    unread: false,
    starred: false,
    hasAttachment: true
  },
  {
    id: 'm-billing',
    accountId: 'corp',
    folderId: 'corp:inbox',
    fromName: 'Бухгалтерия',
    fromAddress: 'buh@example.org',
    subject: 'Акт сверки за ноябрь',
    snippet: 'Проверь, пожалуйста, до конца недели и пришли подписанный скан.',
    at: ago(60 * 76),
    unread: true,
    starred: false,
    hasAttachment: true
  },
  {
    id: 'm-draft-contract',
    accountId: 'corp',
    folderId: 'corp:drafts',
    fromName: 'Черновик',
    fromAddress: 'user@example.org',
    subject: 'Ответ по договору №17',
    snippet: 'Добрый день! По условиям оплаты уточню у финансового отдела и вернусь сегодня.',
    at: ago(96),
    unread: false,
    starred: false,
    hasAttachment: false
  },
  {
    id: 'm-sent-call',
    accountId: 'service-a',
    folderId: 'service-a:sent',
    fromName: 'Пользователь',
    fromAddress: 'user@example.org',
    subject: 'Re: Созвон в 15:00',
    snippet: 'Договорились, буду в 15:00. Ссылку на встречу скину за десять минут.',
    at: ago(60 * 27),
    unread: false,
    starred: false,
    hasAttachment: false
  }
]
