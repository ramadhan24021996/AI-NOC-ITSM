"""
LLM Schema Validation Executor for Incident Triage Pipeline.
Extracted from incident_triage.py for clean modularization (<= 350L).
"""
import asyncio
import json
import logging

logger = logging.getLogger("AI_SUPERVISOR.incident_handler")


async def execute_validated_llm(router, severity_score, prompt, schema_class, max_attempts=3):
    """
    Executes LLM request and enforces validation against the given Pydantic schema_class.
    If parsing fails, it retries up to max_attempts - 1 times (i.e. max 2 retries).
    Logs every invalid output.
    Returns a validated schema instance or raises a ValueError on fail-safe.
    """
    if hasattr(schema_class, "model_json_schema"):
        schema_desc = json.dumps(schema_class.model_json_schema(), indent=2)
    else:
        schema_desc = schema_class.schema_json()

    system_instruction = (
        f"\n\nCRITICAL: You must return ONLY a raw JSON string matching the following JSON schema. "
        f"Do NOT wrap in markdown code blocks, do NOT write markdown ```json, and do NOT include any conversational text. "
        f"Schema fields description:\n"
        f"{schema_desc}\n"
    )

    current_prompt = prompt + system_instruction
    raw_text = ""

    for attempt in range(1, max_attempts + 1):
        logger.info(f"LLM Schema Validation attempt {attempt}/{max_attempts} for schema {schema_class.__name__}")
        llm_response = await router.execute_with_retry(severity_score, current_prompt)

        if llm_response.get("status") != "SUCCESS":
            logger.warning(f"LLM request failed or returned empty response: {llm_response.get('error')}")
            if attempt == max_attempts:
                break
            await asyncio.sleep(1)
            continue

        raw_text = llm_response.get("response", "").strip()

        if raw_text.startswith("```"):
            lines = raw_text.splitlines()
            if lines[0].startswith("```"):
                lines = lines[1:]
            if lines and lines[-1].startswith("```"):
                lines = lines[:-1]
            raw_text = "\n".join(lines).strip()

        if "OFFLINE RULE ENGINE FALLBACK" in raw_text or not raw_text.startswith("{"):
            logger.info(f"Offline rule engine fallback detected for {schema_class.__name__}. Using structured fallback instance.")
            break

        try:
            parsed_json = json.loads(raw_text)
            validated_obj = schema_class(**parsed_json)
            logger.info(f"LLM output successfully validated against {schema_class.__name__}")
            return validated_obj
        except Exception as err:
            logger.error(f"[INVALID LLM OUTPUT] Attempt {attempt} failed schema validation for {schema_class.__name__}. Raw response: {raw_text}. Error: {err}")
            if attempt == max_attempts:
                break
            current_prompt = (
                f"{prompt}\n\n"
                f"Your previous attempt returned: '{raw_text}' which failed validation with error: '{err}'. "
                f"Please fix the format and output ONLY valid JSON matching this schema:\n"
                f"{schema_desc}"
            )
            await asyncio.sleep(1)

    logger.warning(f"LLM schema validation failed all {max_attempts} attempts. Attempting fallback schema construction for {schema_class.__name__}.")
    try:
        if hasattr(schema_class, "construct_default"):
            return schema_class.construct_default(raw_text)
        return schema_class.model_construct(
            executive_summary=f"Automated Rule Fallback: {raw_text or 'System Anomaly'}",
            recommended_actions=[],
            risk_score=50,
            requires_human=True,
        )
    except Exception as fallback_err:
        logger.critical(f"Fallback schema construction failed: {fallback_err}. Engaging fail-safe exception.")
        raise ValueError(f"Failed to generate a valid {schema_class.__name__} from LLM after {max_attempts} attempts.")
