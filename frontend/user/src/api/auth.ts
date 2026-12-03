import { api, userApi } from './client'
import type { GoogleCredentialPayload, TelegramAuthPayload, TelegramMiniAppAuthPayload } from './types'
import { GOOGLE_REDIRECT_API_PATHS } from '../utils/googleRedirect'
import { getAffiliateCode, getAffiliateVisitorKey } from '../utils/affiliate'

interface AffiliateAttributionParams {
    affiliate_code?: string
    affiliate_visitor_key?: string
}

const withAffiliateAttribution = <T extends Record<string, any>>(data?: T) => {
    const payload = { ...(data || {}) } as Record<string, any>
    if (payload.affiliate_code === undefined) {
        const code = getAffiliateCode()
        if (code) payload.affiliate_code = code
    }
    if (payload.affiliate_visitor_key === undefined) {
        const visitorKey = getAffiliateVisitorKey()
        if (visitorKey) payload.affiliate_visitor_key = visitorKey
    }
    return payload
}

export const userAuthAPI = {
    sendVerifyCode: (data: any) => userApi.post('/auth/send-verify-code', data),
    register: (data: any) => userApi.post('/auth/register', withAffiliateAttribution(data)),
    login: (data: any) => userApi.post('/auth/login', data),
    verify2FA: (data: { challenge_token: string; code?: string; recovery_code?: string }) =>
        userApi.post('/auth/login/verify-2fa', data),
    telegramLogin: (data: TelegramAuthPayload) =>
        userApi.post('/auth/telegram/login', withAffiliateAttribution(data)),
    telegramMiniAppLogin: (data: TelegramMiniAppAuthPayload) =>
        userApi.post('/auth/telegram/miniapp/login', withAffiliateAttribution(data)),
    telegramOidcStart: (params?: AffiliateAttributionParams) =>
        userApi.get('/auth/telegram/oidc/start', { params: withAffiliateAttribution(params) }),
    telegramOidcCallback: (data: { code: string; state: string } & AffiliateAttributionParams) =>
        userApi.post('/auth/telegram/oidc/callback', withAffiliateAttribution(data)),
    googleLogin: (data: GoogleCredentialPayload) =>
        userApi.post('/auth/google/login', withAffiliateAttribution(data)),
    googleRedirectIntent: (data?: AffiliateAttributionParams) =>
        userApi.post(GOOGLE_REDIRECT_API_PATHS.loginIntent, withAffiliateAttribution(data), { credentials: 'include' }),
    googleRedirectExchange: (data?: AffiliateAttributionParams) =>
        userApi.post(GOOGLE_REDIRECT_API_PATHS.loginExchange, withAffiliateAttribution(data), { credentials: 'include' }),
    completeInviteRegistration: (data: { invite_ticket: string; invite_code: string } & AffiliateAttributionParams) =>
        userApi.post('/auth/invite/complete', withAffiliateAttribution(data)),
    forgotPassword: (data: any) => userApi.post('/auth/forgot-password', data),
}

export const userTotpAPI = {
    status: () => userApi.get('/me/2fa/status'),
    setup: () => userApi.post('/me/2fa/setup', {}),
    enable: (data: { code: string }) => userApi.post('/me/2fa/enable', data),
    disable: (data: { code?: string; recovery_code?: string }) => userApi.post('/me/2fa/disable', data),
    regenerateRecoveryCodes: (data: { code: string }) =>
        userApi.post('/me/2fa/recovery-codes/regenerate', data),
}

export const captchaAPI = {
    image: () => api.get('/public/captcha/image'),
}

export const configAPI = {
    get: () => api.get('/public/config'),
}
