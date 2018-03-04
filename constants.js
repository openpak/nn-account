const ENV = process.env.NODE_ENV || 'dev';

let fs = require('fs'),
    path = require('path');

module.exports = {
    URL_ENDPOINTS: {
        mii: 'http://mii-secure.account.riiu.net/'
    },
    LATEST_SYSTEM_VERSION: '0230',
    MINIMUN_SYSTEM_VERSION: '0209',
    PID_SORT_LIST: '0123456789',
    VALID_CLIENT_ID_SECRET_PAIRS: {
        // 'Key' is the client ID, 'Value' is the client secret
        'REDACTED_CLIENT_ID': 'REDACTED_CLIENT_SECRET', // Possibly WiiU exclusive?
        'REDACTED_CLIENT_ID': 'REDACTED_CLIENT_SECRET', // Possibly 3DS exclusive?
        'REDACTED_CLIENT_ID': 'REDACTED_CLIENT_SECRET', // Possibly 3DS exclusive?
    },
    REGEX: {
        HEADER_FORMATS: {
            DEVICE_ID: /^\d{10}$/g,
            REGION: /^\d+$/g,
            SYSTEM_VERSION: /^\d+$/g,
        }
    },
    REGION_CODES_NUM: {
        '4': 'EUR',
        '2': 'US'
    },
    REGION_CODES_STR: {
        EUR: 4,
        US: 2
    },
}