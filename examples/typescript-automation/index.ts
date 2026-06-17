import * as resend from "@pulumi/resend";

// A published template is required before an automation can reference it.
const welcomeTemplate = new resend.Template("welcomeTemplate", {
    name: "automation-welcome-template",
    html: "<h1>Welcome to {{{PRODUCT_NAME}}}</h1><p>Thanks for signing up.</p>",
    subject: "Welcome aboard",
    published: true,
    variables: [
        {
            key: "PRODUCT_NAME",
            type: "string",
            fallbackValue: "Resend",
        },
    ],
});

// Create a simple automation workflow that sends the published template.
const automation = new resend.Automation("welcomeSequence", {
    name: "Welcome Sequence",
    status: "enabled", // Now enabled
    steps: [
        {
            key: "trigger",
            type: "trigger",
            config: { event_name: "user.created" },
        },
        {
            key: "wait_1_day",
            type: "delay",
            config: { duration: "1 day" },
        },
        {
            key: "send_welcome",
            type: "send_email",
            // Reference the published template by id; a draft would fail with a 422.
            config: { template_id: welcomeTemplate.id },
        },
    ],
    connections: [
        { from: "trigger", to: "wait_1_day" },
        { from: "wait_1_day", to: "send_welcome" },
    ],
});

export const templateId = welcomeTemplate.id;
export const automationId = automation.id;
export const automationStatus = automation.status;
