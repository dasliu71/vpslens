import { language } from './language'
export const t = (cn: string, en: string) => (language === 'zh' ? cn : en)
