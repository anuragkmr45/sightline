const marketingHost = (import.meta.env.VITE_MARKETING_HOST || '').trim().toLowerCase();
const dashboard = (import.meta.env.VITE_DASHBOARD_URL || '').trim();
export const dashboardBaseURL = dashboard ? new URL(dashboard).origin : window.location.origin;

export const isMarketingHost = () => {
  const host = window.location.hostname.toLowerCase();
  return !!marketingHost && dashboardBaseURL !== window.location.origin &&
    (host === marketingHost || host === `www.${marketingHost}`);
};

export const contactEmail = (import.meta.env.VITE_CONTACT_EMAIL || '').trim();
export const whatsAppNumber = (import.meta.env.VITE_WHATSAPP_NUMBER || '').replace(/\D/g, '');
export const contactEnabled = !!(whatsAppNumber || contactEmail);
export const sourceURL = (import.meta.env.VITE_SOURCE_URL || '').trim();
